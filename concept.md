# mdwizard

mdwizard is a local-only, web-based markdown editor with comment threads, built
for working on documents with an agent. An agent starts mdwizard on a directory
of markdown files and gets a URL. The user opens the docs in a browser, where
they are always editable in place, and leaves comments on selected text. The
agent picks those comments up through the CLI, edits the files, replies, and
marks threads resolved. Both sides can edit the same document at the same time
and their changes merge automatically. It should feel like Google Docs with an
agent as the second collaborator.

## Goals

- Works with any agent that can run shell commands. No agent-specific protocol.
- Single Go binary, no runtime dependencies, frontend embedded.
- Serves a directory of markdown files out of the box.
- WYSIWYG editing in the browser. No edit mode, no save button.
- The human and the agent edit simultaneously; changes merge automatically.
- The sync model is a CRDT, so more human collaborators can be added later
  without replacing the core.
- Comments, threads and full document history persist across restarts.

## Non-goals

- Accounts, permissions and presence (other people's cursors) in v1. The sync
  layer supports any number of editors; the product around it assumes one user
  and one agent for now.
- Hosting on a public network.
- Becoming a general markdown formatter. mdwizard should leave text it was not
  asked to change exactly as it found it.

## Architecture

    browser (TypeScript) <--WebSocket--> mdwizard serve <--> SQLite
                                              ^   ^
                agent --CLI (HTTP)------------+   +--watch/write-- *.md on disk
                agent --edits files directly-------------------------^

- **The agent's interface to content is the files on disk.** It edits them
  with whatever tools it already has. mdwizard never requires the agent to
  write through it.
- **The server is the hub.** It holds the CRDT state of every document,
  integrates changes arriving from browsers and from disk, writes the
  resulting text back to disk, and relays changes to every browser.
- **The shared document has no line wrapping in it.** The CRDT holds each
  paragraph as one logical line. Hard wrapping exists only in the file on
  disk, and the server is the only party that translates between the two.
- **The server treats markdown as text almost everywhere.** The CRDT, diffing
  and comment anchoring operate on source text. The server parses block
  structure for one purpose, the disk translation. Only the browser builds a
  full document tree.
- **SQLite holds history, threads and messages.** The server is the only
  process that touches the database. CLI subcommands other than `serve` are
  thin HTTP clients of the running server, so every agent action reaches the
  browser immediately.

### Layout on disk

    <root>/
      *.md, **/*.md          the documents
      .mdwizard/
        mdwizard.db          SQLite database
        server.json          address + token of the running server
        session.json         the token and port, kept between runs
        .gitignore           contains "*", so the directory ignores itself

`server.json` is how the CLI finds the server: it walks up from the working
directory to the nearest `.mdwizard/`. It is written at startup with mode 0600
and removed on shutdown. Before trusting it, the CLI asks the server at that
address which directory it serves; a file left by a killed server, or a port
since taken by something else, reads as "no server running".

Directories whose name starts with a dot, and `node_modules`, are not served
or watched. Symlinks are never followed, whether to a file or a directory.

## Editing

### WYSIWYG

The document view is the editor. It is built on ProseMirror, with the markdown
parsed in the browser by a parser that reports exact source offsets for every
node (micromark and mdast, the parser behind remark). Those offsets are what
tie the editor to the source text: they map a selection to a source range for
comments, and a changed node to the source range it replaces.

**Source fidelity is the hard requirement.** The agent reads and edits the raw
file, so a human fixing one typo must not reformat the rest of the document.

- Only the top-level blocks the user actually changed are serialized back to
  markdown. Every other block is written back byte for byte.
- The editor never deals with line wrapping. See below.
- Anything the editor has no node type for (raw HTML, frontmatter, unknown
  extensions) is kept as an opaque block showing its source, editable as plain
  text. Nothing is ever dropped because the editor did not understand it.
- A changed block is not simply rewritten in the editor's own style (`-`
  bullets, `*` emphasis, ATX headings, unpadded tables). The user's change is
  worked out in that style and then applied to the block's original text with
  a three-way merge, so a list written with `*` bullets keeps them when one
  item is edited. If the result does not read back as what the editor shows,
  the plain rewrite is used instead.
- An edit is narrowed to the characters that changed. Typing a letter into a
  word inserts one character; it does not replace the word.
- After a pause in typing, blocks the user changed are parsed again and
  compared with the editor. If they differ, the editor is corrected to match
  the source. The block holding the cursor is left until the cursor moves on,
  because it may be in a state markdown cannot express, such as an empty
  paragraph.
- The editor has two states markdown cannot hold, and both stay local until
  they resolve: an empty paragraph takes up no source at all, and trailing
  spaces in a paragraph are kept in the source as plain spaces.

### Line wrapping

In Google Docs a line break inside a paragraph is not part of the document; it
is something each screen works out for itself. mdwizard does the same. Where a
hard-wrapped file breaks its lines is a property of that file on disk, not of
the shared document, so it is not replicated and cannot conflict.

There are two forms of every document:

- **Logical text**, in the CRDT and in every browser: each paragraph is a
  single line. This is what editors change and what merges.
- **Disk text**, in the file: the same content, hard-wrapped or not, as its
  author left it.

The server translates in both directions and remembers, per block, the disk
text it last read or wrote.

- **Disk to logical.** Soft line breaks inside paragraphs are replaced by a
  space, along with the container prefix that follows them (list indentation,
  `>`). Hard breaks, code blocks, tables and raw HTML are left alone. The
  result is diffed against the logical text to get the agent's change. An
  agent that only re-wraps a paragraph has changed nothing in the document.
- **Logical to disk.** A block whose logical text has not changed is written
  back with exactly the bytes it had. A block that has changed is wrapped
  afresh. Because this happens in one place, from one input, there is nothing
  for two editors to disagree about.
- **Blocks the agent wrote keep the agent's line breaks**, well wrapped or
  not, until someone changes their content. mdwizard does not reflow text
  nobody edited through it.

Wrapping rules:

- **Width is inferred per document** from its existing prose: if paragraphs
  span several lines and those lines stay under a common length, the document
  is hard-wrapped at that width. If paragraphs are single long lines, the
  document is unwrapped and is left that way. `serve --wrap <n|off>` overrides
  the inference, and sets the width for new, empty documents.
- **Wrapping is markdown-aware.** Continuation lines get the indentation and
  prefixes of their container. A line is never broken where the next line
  would start with something that changes its meaning (a list marker, `#`,
  `>`, a fence). Headings, tables, code blocks and link destinations are
  never wrapped.
- **When in doubt, leave the newline.** If the server is not certain a line
  break is a soft break, it stays in the logical text as it is. The editor
  shows a stray soft break as a space, so the failure is harmless.

### Sync and merge

The logical text of each document is a sequence CRDT, held by the server and by
every open browser tab. Each character has a stable identity, and an edit is an
operation on those identities (insert after this character, delete that one).
Operations can arrive in any order and every replica converges on the same
text, with no central arbiter deciding who wins.

- **Browser.** An editor change becomes a source range replacement through the
  node-to-source mapping, then CRDT operations, sent over the WebSocket as the
  user types. Remote operations go the other way: the affected source ranges
  are re-parsed and applied as minimal editor edits, so the cursor, the
  selection and anything typed in the meantime survive. Undo only undoes the
  user's own changes.
- **Disk.** When a file changes and its content is not what the server last
  wrote, the server converts it to logical text, diffs that against its base
  and turns the diff into operations authored by the agent.
- **Server.** Integrates operations, relays them to the other clients, and
  writes the disk text atomically (temp file plus rename, so the agent never
  reads a half-written file). Operations are stored before they are relayed
  or written out, so a browser never holds state the server could lose.

A browser numbers its batches of operations and keeps each until the server
echoes it back. After a reconnect it says how far through the server's log it
got, receives what it missed (or the whole state, if the log has been
compacted past that point), and sends again whatever was not acknowledged.
Applying an operation twice does nothing, so this is safe.

What concurrent edits do:

- Edits in different places, including different words of one sentence, both
  apply.
- Insertions at the same place are both kept, each as a contiguous run.
- If two sides rewrite the same sentence at once, both rewrites end up in the
  text. Nobody's typing is silently discarded; the duplication is visible and
  one side removes it. This is the same behaviour as Google Docs.

#### Why the CRDT is over source text

The usual way to make ProseMirror collaborative is a CRDT over the editor's
document tree. That is the wrong fit here:

- The agent's interface is the markdown file. With a tree CRDT the tree is the
  truth and the file is an export of it, which is exactly the whole-file
  reformatting the fidelity rules exist to prevent.
- The server would have to convert between markdown and the editor's tree to
  take in agent edits, which means running the editor's JavaScript on the
  server.

A CRDT over the source text keeps the file as the truth and keeps the editor's
document model out of the Go server. The cost is that the browser needs the
node-to-source mapping to translate in both directions, but the fidelity rules
already require that mapping.

#### Implementation

The CRDT is written in-house, once in Go and once in TypeScript, from the same
specification and checked against a shared set of conformance cases (operation
sequences and the text they must converge to). It is a core data structure of
the product, and a plain-text sequence CRDT is small. Documents are a few
hundred kilobytes at most, so tombstones and metadata overhead do not matter.

The CRDT state of each document is persisted, so a browser tab that was
offline or that outlives a server restart can reconnect and sync. If a file
changed while the server was not running, the difference is integrated as an
agent edit on startup.

#### Stale agent writes

An agent may read a file, think for a while, then write the whole file back,
unaware of what the user typed in between. Diffed against head, that write
would look like the agent deleting the user's recent work.

A CRDT does not solve this by itself: a file write carries no record of what
the agent had read. The server therefore keeps the states the file has had
since the agent last wrote it, and picks the agent's base by looking for the
one the incoming content is closest to. If the content is a small change
against an older state and a larger one against head, the older state is the
base. The agent's change relative to that base is then merged with what has
happened since, the way the CRDT would merge two concurrent edits: what
either side deleted is gone, what either side inserted is kept.

Three rules keep the heuristic from doing harm:

- Only states since the agent's own last write are candidates. Otherwise an
  agent taking back something it wrote would produce a file equal to an older
  state, and be read as having written from it.
- An older state is only chosen when the incoming content is mostly that
  state. A write that replaces most of the document is applied as written.
- Ties go to head.

When a merge happens, the file exactly as the agent wrote it is kept as a
version of its own, so history has both sides.

Known limit: if the user adds some words and the agent then writes a file
that differs from the current one only in not having those words, the server
cannot tell a stale write from a deliberate deletion. It keeps the user's
words.

The watcher also has to avoid reading a file partway through being written.
It waits for a file to be quiet for a moment before reading it, longer if the
file is empty or has suddenly lost more than half its size.

`mdwizard guide` also tells the agent to re-read a file immediately before
editing and to prefer targeted edits over whole-file rewrites.

## History

- A version is a full snapshot of a document's text with its author (`agent`,
  or the name of a human editor) and time span. Markdown is small; snapshots
  keep the design simple and make a diff a pure function of two versions.
- With continuous sync there is no save to hang a version on, so the user's
  edits are coalesced: consecutive changes with no long pause between them
  extend the current version. A new version starts when the author changes,
  after an idle gap, or when a thread is created or resolved.
- Each write by the agent is a version of its own.
- Anything not written through the browser is attributed to the agent.
- Any two versions can be diffed. The UI has a history panel with the version
  list and a diff view, by default each version against its predecessor.
- A past version can be restored, which applies it as a new edit on top of
  head rather than rewinding.
- Versions store the disk text, so restoring one brings back its exact bytes.
  Diffs are computed on logical text, so a paragraph that was only re-wrapped
  does not show up as a change.
- History is independent of the CRDT's internal state.
- On startup, a file that differs from its last recorded version gets a new
  version, so edits made while mdwizard was not running are not lost from
  history.

TODO: renames are seen as a delete plus a new document, so history and comments
do not follow a renamed file in v1.

## Comments

### Threads

- The user selects text in the document and starts a thread.
- A thread has an ordered list of messages, each authored by `user` or `agent`.
- The agent may reply without resolving, to ask a question or push back.
- Either side may resolve. The user may reopen a resolved thread.
- Resolved threads stay viewable (collapsed by default).
- A thread records the version it was created on and the version at which it
  was resolved. The diff between those two is shown on the resolved thread, so
  the user can see what the agent did about it without rereading the doc.
- Threads attach to a text selection. There are no file-level comments.

### Anchoring

A thread is anchored to a range of the logical text. The anchor is a pair
of CRDT positions (the identities of the characters at its start and end),
plus the quoted text and a short prefix and suffix of context.

- Because character identities are stable, anchors need no adjusting when text
  is inserted or deleted around or inside them. They are resolved to offsets
  whenever they are read. For the CLI they are resolved to line numbers in the
  file on disk, since that is what the agent sees.
- If the anchored text itself is deleted and rewritten, the server falls back
  to finding the quote, then the context, then a fuzzy match, and re-anchors.
- If nothing matches, the thread is marked **outdated**: it stays in the
  sidebar with its original quote but has no highlight in the document.
  Threads never disappear because text changed.

## CLI

    mdwizard serve [dir] [--addr 127.0.0.1:0]   start the server, print the URL
    mdwizard wait [--timeout d]                 block until threads need the agent
    mdwizard threads [--all] [--file path]      list threads
    mdwizard show <thread>                      one thread in full
    mdwizard reply <thread> <message>           reply without resolving
    mdwizard resolve <thread> [message]         resolve, optionally with a reply
    mdwizard url                                print the URL again
    mdwizard guide                              the agent workflow, start to finish

- Output is JSON by default for every command the agent reads from, with a
  `--text` flag for humans.
- `wait` returns the threads that are **awaiting the agent**: open threads whose
  latest message is from the user. A thread the agent replied to is not
  returned again until the user answers. Each returned thread includes the file
  path, current line range, quoted text, outdated flag and all messages, which
  is everything needed to act on it without a second call.
- `wait` exits 0 with threads, or with a distinct exit code on timeout, so it
  can be run in a loop or as a background command.
- Exit codes: 0 success, 1 error, 2 `wait` timed out, 3 no server running.
- Each thread carries the absolute path of its file as well as the path
  relative to the served directory, so the agent can open it from anywhere.

### Agent workflow

    mdwizard serve docs/ &        # give the user the printed URL
    loop:
      mdwizard wait               # blocks; prints threads as JSON
      edit the files              # with the agent's own tools
      mdwizard resolve <id> "..." # or reply <id> "..." to ask a question

### Help

An agent that has never seen mdwizard must be able to drive it from the help
output alone.

- `mdwizard` with no arguments and `mdwizard help` print the commands and the
  workflow loop above.
- Every subcommand has `--help` with an example and a description of its output.
- `mdwizard guide` prints the full workflow, the JSON shapes, the exit codes,
  and how to edit safely while the user is also editing.
- `mdwizard serve` prints the URL and a pointer to `mdwizard guide` on startup.
- Errors say what to do next (`no server running; start one with "mdwizard
  serve <dir>"`).

## Web UI

- **Sidebar, left**: file tree of markdown files under the root, with a count
  of open threads per file.
- **Centre**: the document, always editable, with highlights on commented
  ranges. The agent's changes appear in place as they land, briefly marked so
  the user notices them. A toolbar and the usual shortcuts cover formatting,
  and typing markdown (`# `, `- `, `**bold**`, a pasted or typed address)
  turns into what it means.
- **Sidebar, right**: threads for the current document, positioned next to
  their anchors; outdated and resolved threads grouped separately.
- **History**: version list for the current document and a diff view.
- If the connection to the server drops, the editor says so, keeps accepting
  edits, and merges them on reconnect.
- Several tabs may be open on the same document; each is just another replica.

## Markdown

- GFM: tables, task lists, strikethrough, autolinks. Fenced code with syntax
  highlighting.
- Relative links between documents navigate within the app, on Ctrl or Cmd
  click; a plain click places the cursor. Relative images are served from the
  root.
- Images on other hosts are not loaded; they show as their alt text. The page
  makes no request to anywhere but the server it came from.
- Raw HTML is shown as source, not rendered.
- Not in v1: mermaid, math, a raw-source editing mode.

## Security

Comments are prompt input to an agent that usually has shell access, so the
write path to the comment store has to be closed to everything except the
user's own browser tab and the CLI.

- Each served directory has a random token, generated on first run and kept
  in `.mdwizard/session.json` (mode 0600) with the port. It is in the printed
  URL and in `server.json`; the browser exchanges it for an HttpOnly,
  SameSite=Strict cookie. All API calls and the WebSocket need it. Keeping
  the token and port between runs is what lets a tab left open carry on after
  the server is restarted.
- The CLI authenticates with the token as a bearer header, the browser with
  the cookie. Which one it was decides whether a message is from the agent or
  the user.
- Requests are checked against the expected Host and Origin, which blocks
  other websites from reaching the local port and blocks DNS rebinding.
- Default bind is 127.0.0.1. Binding to 0.0.0.0 is allowed and prints a
  warning; the token is then the only thing protecting the server on the LAN.
- All file access is confined to the root. Only markdown files are writable,
  and besides them only images are readable. Symlinks are refused.
- The page is served with a content security policy that allows scripts and
  connections only from the server itself. Link targets other than http,
  https, mailto and relative paths are never put in an href.

## Stack

- **Go**, single binary. Frontend assets embedded with `go:embed`.
- **SQLite** through a pure-Go driver (`modernc.org/sqlite`), so there is no
  cgo and cross-compiling stays trivial.
- **fsnotify** for file watching, **coder/websocket** for the socket.
- **goldmark** on the server, for block structure only: finding the soft line
  breaks to remove and the blocks to wrap. It renders nothing.
- **TypeScript** frontend, no UI framework, bundled with esbuild. The built
  bundle is committed in `web/dist`, so `go build` needs no node.
- **ProseMirror** for the editor (with prosemirror-tables), **micromark** and
  **mdast** for parsing and writing markdown, **lowlight** for highlighting.
- Tests: testify in Go, node's test runner in TypeScript, Playwright driving
  the system's Chrome for the browser.
- Written in-house, because they are the core of the product: the sequence
  CRDT (Go and TypeScript), diff and line wrapping (Go), and the mapping
  between editor nodes and source ranges (TypeScript).

## Data model

    documents(id, path, crdt_state, crdt_seq, disk_hash, disk_seq,
              created_at, deleted_at)
    ops(document_id, seq, data)
    versions(id, document_id, content, hash, author, pinned,
             started_at, ended_at)
    threads(id, document_id, status, created_version_id, resolved_version_id,
            quote, prefix, suffix, start_pos, end_pos, outdated,
            created_at, resolved_at)
    messages(id, thread_id, author, body, created_at)

`ops` is the log of operation batches since the stored `crdt_state`; the two
together are a document's replica, and the log is folded into the state from
time to time. `disk_hash` and `disk_seq` record what the file held when the
server last read or wrote it, which is how a restart tells an edit made while
it was down from an edit it had stored but not yet written out. A pinned
version is one a thread refers to; it is never extended.

`author` is a free-form name rather than a two-value flag, so more human
editors need no schema change. Schema changes go through numbered migrations
from the first version.

## Risks and known limits

- **Stale agent writes.** Base detection is a heuristic, described above with
  the case it cannot decide. History has both sides whenever it merges.
- **Two CRDT implementations.** The Go and TypeScript versions must agree
  exactly or replicas diverge. The shared conformance cases, plus a
  randomized convergence test that runs both together, are what guard this.
- **Two markdown parsers.** micromark in the browser and goldmark on the
  server can disagree at the edges about what is a paragraph. The server only
  uses its parse to decide which newlines are soft breaks, and leaves any
  doubtful one in place, so a disagreement costs an unwrapped line, not a
  corrupted document.
- **Merge quality.** A text CRDT guarantees convergence, not valid markdown.
  When both sides touch the same construct (a table row, a link) the result
  can be syntactically odd. History is the safety net.

TODO, none of them needed for one user and one agent:

- Deleted text is kept in the CRDT as tombstones for ever. They cost a few
  bytes per edit and are never collected.
- A change from elsewhere re-parses a window of blocks around it, which is
  cheap; a change to link definitions re-parses the whole document.
- Renames are a delete plus a new document.
- There is no presence, and nothing in the UI names a second human, though
  the sync layer and the schema allow one.
- Images can be typed or pasted as markdown; there is no upload.

## Completion criteria

v1 is done when every criterion below holds. Each one is meant to be checked by
an automated test unless it says otherwise. "Round trip" means disk text to
logical text and back with no edits in between.

### Build and packaging

- B1. `go build` produces one binary that runs with no other files, no cgo and
  no node installed.
- B2. The binary serves the embedded frontend; the browser makes no request to
  any other host.
- B3. First run on a directory creates `.mdwizard/` with the database and a
  `.gitignore`, and changes no markdown file.

### CLI and help

- C1. `mdwizard`, `mdwizard help` and `<subcommand> --help` all work with no
  server running.
- C2. An agent given only the text of `mdwizard guide` can complete the review
  loop below. Checked by hand with at least two different agents.
- C3. Every command the agent reads from emits valid JSON matching the shapes
  documented in `guide`. Exit codes match the documentation.
- C4. Any command that needs a server and finds none exits non-zero with a
  message naming the command to start one.
- C5. `wait` returns only open threads whose latest message is from the user;
  returns immediately if any exist; otherwise blocks until one does; exits with
  the documented timeout code when `--timeout` elapses.
- C6. A thread the agent replied to is not returned by `wait` again until the
  user adds a message. A resolved thread is returned again only if reopened
  with a new user message.

### The review loop, end to end

- L1. In a browser test: the user selects text and comments; `wait` returns the
  thread with the correct file, line range in the file on disk, and quote; the
  agent's file edit appears in the open page without a reload; `resolve` marks
  the thread resolved in the page; the resolved thread shows the diff of what
  changed.
- L2. The same loop works with `reply` in place of `resolve`, followed by a
  user answer and a second `wait`.

### Editing and source fidelity

- E1. Opening a document and changing nothing never changes the file.
- E2. Round trip is byte-identical for every file in the test corpus. The
  corpus includes hard-wrapped and unwrapped prose, nested lists, blockquotes,
  tables, code blocks, raw HTML, frontmatter, CRLF line endings, and files with
  and without a trailing newline.
- E3. After a user edit inside one top-level block, every byte of the file
  outside that block is unchanged.
- E4. Content the editor has no node type for is still present, byte for byte,
  after edits elsewhere in the document.
- E5. Every GFM construct in the Markdown section can be created and edited in
  the editor, and the markdown written for it parses back to the same content.
- E6. There is no save action. A user edit reaches the file within one second
  of the user pausing.

### Line wrapping

- W1. The CRDT text never contains a soft line break that the server
  recognised as one.
- W2. A block the user edited is written at the document's inferred width; a
  document inferred as unwrapped is never wrapped.
- W3. A block whose logical text did not change keeps its exact disk bytes,
  including blocks the agent wrapped badly.
- W4. An agent write that only re-wraps text produces no operations, no new
  version and no change in the browser.
- W5. Wrapping never changes meaning: for every wrapped block, the wrapped text
  and the logical text parse to the same content. Checked with generated
  paragraphs containing words that look like list markers, headings, quotes
  and fences.
- W6. `--wrap` overrides inference in both directions.

### Sync and convergence

- S1. The Go and TypeScript CRDTs pass the same conformance cases.
- S2. Randomized test: several replicas, mixing both implementations, apply
  random concurrent edits with operations delivered in random order, delayed
  and duplicated. Once all operations are delivered, all replicas hold
  identical text.
- S3. A browser edit and an agent file write to different words of the same
  paragraph, made concurrently, both survive.
- S4. No keystroke is ever lost: text typed in the browser while agent writes
  are landing is present in the converged document.
- S5. A remote change does not move the user's cursor relative to the text
  around it, and undo reverts only the user's own edits.
- S6. A tab that loses its connection keeps accepting edits and converges on
  reconnect, including across a server restart.
- S7. Two tabs on one document converge.
- S8. The file on disk always equals the disk form of the server's current
  text once writes settle, and is never observed half-written.

### Stale agent writes

- A1. Scenario test: the agent's content is derived from an older state while
  the user has since edited another part of the document. After the agent's
  whole-file write, both the agent's change and the user's edits are present.
- A2. The same scenario, with the write made through a temp file and rename,
  and through truncate and rewrite, gives the same result.
- A3. A genuine large rewrite by the agent, based on current content, is
  applied as written.

### Comments and anchoring

- T1. A thread's highlight stays on the same text after insertions and
  deletions before it, after it and inside it, from either side.
- T2. When the anchored text is deleted, the thread becomes outdated, remains
  listed with its original quote, and can still be replied to and resolved.
- T3. Reply, resolve and reopen each work from the browser; reply and resolve
  each work from the CLI; each appears on the other side without a reload.
- T4. The line range the CLI reports for a thread matches the quoted text's
  position in the file on disk at that moment.
- T5. A re-wrap of the paragraph a thread is anchored in leaves the thread
  attached to the same words.

### History

- H1. Every change to a document is recoverable: for any past moment between
  edit bursts, a version exists holding the file as it was.
- H2. Versions are attributed to the correct author. A burst of typing produces
  one version, not one per keystroke.
- H3. Any two versions of a document can be diffed in the UI, and a change of
  wrapping alone shows as no change.
- H4. Restoring a version puts its exact bytes on disk and records the restore
  as a new version; nothing after it is deleted from history.
- H5. Edits made to files while mdwizard was not running appear as a version
  on the next start.

### Directory

- D1. Every markdown file under the root, at any depth, is listed and
  editable. Non-markdown files are not listed, and neither is anything under
  `.mdwizard/`, another directory whose name starts with a dot, or
  `node_modules`.
- D2. Files created, deleted or changed on disk while the server runs are
  reflected in the file tree and in open documents without a reload.
- D3. Relative links between documents navigate inside the app; relative
  images render.

### Persistence

- P1. Threads, messages, history and CRDT state survive a server restart,
  including a kill with no clean shutdown.
- P2. After an unclean stop, a stale `server.json` does not prevent a new
  `serve`, and CLI commands do not talk to a dead address.

### Security

- X1. Every API route and the WebSocket reject requests without the token.
- X2. Requests with a foreign `Origin` or an unexpected `Host` are rejected,
  with or without the token.
- X3. No request can read or write a path outside the root, including through
  `..`, absolute paths and symlinks. Only markdown files can be written.
- X4. The default bind is loopback. Binding to a non-loopback address prints a
  warning.
- X5. Markdown content cannot run script in the page: raw HTML, `javascript:`
  links and event-handler attributes are all inert.

### Performance

- R1. On a 500 KB document, typing stays responsive: input to paint under
  50 ms. Checked by hand and with a browser trace.
- R2. An agent's file write is visible in an open browser within 500 ms.
- R3. A directory of 1,000 markdown files starts serving within two seconds.

### Code

- Q1. Tests are table-driven with descriptive case names and use an assertion
  library; the CRDT, diff, wrapping and anchoring each have their own suite.
- Q2. The browser tests (L, E, S, T groups) run headless from one command.
- Q3. `go vet`, the TypeScript compiler in strict mode, and the full test
  suite pass with no skipped tests.
