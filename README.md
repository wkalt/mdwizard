# mdwizard

A local markdown editor with comment threads, for working on documents with an
agent.

The agent starts mdwizard on a directory of markdown files and gets a URL. You
open it in a browser, edit the documents in place, and comment on selected
text. The agent picks the comments up through the CLI, edits the files with
its own tools, and resolves the threads. You both edit at the same time and
the changes merge.

## Install

    go install github.com/wkalt/mdwizard@latest

## Use

    mdwizard serve docs/

prints a URL to open. Everything else is for the agent:

    mdwizard wait                    block until there are comments to handle
    mdwizard reply <id> "question"   answer without resolving
    mdwizard resolve <id> "done"     resolve, after editing the file

`mdwizard guide` is the whole workflow, written for an agent that has never
seen the tool. Point your agent at it.

State lives in `docs/.mdwizard/`, which ignores itself in git.

The server listens on 127.0.0.1. `--addr 0.0.0.0:<port>` makes it reachable
from other machines, over plain HTTP: anyone on the network who has the URL
can read and edit the files, and the token in it is not encrypted in transit.
Use that only on a network you trust.

## Build

    go build

needs only Go 1.27 or later. The frontend bundle is committed in `web/dist`.
After changing anything under `web/src`:

    make build

which needs node 18 or later.

## Test

    make test

runs the static checks, the Go and TypeScript unit tests, and the browser
tests. The browser tests drive the real binary with the Chrome installed on
the machine; nothing is downloaded.

## Design

[concept.md](concept.md) is the design: how the two forms of a document
(wrapped on disk, unwrapped in the editor) are kept apart, how edits merge,
how comments stay anchored, and the criteria this version was built to.

The short version:

- The files on disk are the agent's interface. mdwizard never asks the agent
  to write through it.
- The text of each document is a sequence CRDT, shared by the server and
  every open tab. Line wrapping is not part of it; that belongs to the file.
- An edit in the browser rewrites the block that changed and nothing else, so
  the file keeps its author's formatting.
- Comments, history and the CRDT state are in SQLite.

## License

MIT. See [LICENSE](LICENSE).
