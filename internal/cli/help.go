package cli

import (
	"fmt"
	"strings"
)

const loop = `  mdwizard serve docs/ &          start the server; give the user the URL it prints
  loop:
    mdwizard wait                 blocks until the user has commented; prints threads
    (edit the files)              with your own tools, re-reading each file first
    mdwizard resolve <id> "..."   or: mdwizard reply <id> "..." to ask a question
`

func overview() string {
	var sb strings.Builder
	sb.WriteString(`mdwizard - a local markdown editor with comment threads, for working on
documents with an agent.

The user reads and edits the documents in a browser and comments on selected
text. The agent picks the comments up here, edits the files, and resolves them.

Commands:
`)
	for _, c := range commands {
		fmt.Fprintf(&sb, "  %-9s %s\n", c.name, c.summary)
	}
	sb.WriteString(`
The loop an agent runs:
` + loop + `
Run "mdwizard guide" for the full workflow, output formats and exit codes.
Run "mdwizard <command> --help" for one command.
`)
	return sb.String()
}

const clientFlags = `  --dir <path>   where to look for the server (default: the current directory
                 and its parents)
  --text         print for a person to read instead of JSON
`

const serveUsage = `Usage: mdwizard serve [dir] [--addr host:port] [--wrap auto|off|<columns>]

Serves the markdown files under dir (default: the current directory) and
prints the URL to open in a browser. Runs until interrupted. Run it in the
background and pass the URL on to the user.

  --addr   address to listen on (default 127.0.0.1:0, a free local port).
           Use 0.0.0.0:<port> to reach it from another machine; anyone on
           the network who has the URL can then read and edit the files.
  --wrap   how to wrap paragraphs edited in the browser. "auto" (default)
           follows each file's own width, "off" never wraps, a number wraps
           at that column.

Example:
  mdwizard serve docs/
  mdwizard serving /home/me/project/docs
    URL:   http://127.0.0.1:41873/?token=3f9c...
    Guide: mdwizard guide

State is kept in <dir>/.mdwizard/. Only one server runs per directory.
`

const waitUsage = `Usage: mdwizard wait [--timeout <duration>]

Blocks until at least one thread is waiting for the agent, then prints all
that are and exits 0. A thread is waiting when it is open and its last message
is from the user. A thread you replied to is not returned again until the user
answers.

  --timeout   give up after this long, e.g. 90s or 10m (default: wait forever)
` + clientFlags + `
Output: {"threads": [<thread>, ...]}   (see "mdwizard guide" for <thread>)

Exit codes: 0 threads are waiting, 2 timed out with none, 3 no server running.

Example:
  mdwizard wait --timeout 9m
`

const threadsUsage = `Usage: mdwizard threads [--all] [--file <path>]

Lists open threads without blocking.

  --all    include resolved threads
  --file   only threads on this file (path relative to the served directory)
` + clientFlags + `
Output: {"threads": [<thread>, ...]}

Example:
  mdwizard threads --file plan.md
`

const showUsage = `Usage: mdwizard show <id>

Prints one thread with all of its messages.
` + clientFlags + `
Output: <thread>

Example:
  mdwizard show 3
`

const replyUsage = `Usage: mdwizard reply <id> <message>

Adds a message to a thread and leaves it open. Use it to ask the user a
question or to explain why you are not making a change. The thread comes back
from "mdwizard wait" when the user answers.

The message is the rest of the line; quote it. Use "-" to read it from stdin.
` + clientFlags + `
Output: <thread>

Example:
  mdwizard reply 3 "Do you mean calendar Q3 or fiscal Q3?"
`

const resolveUsage = `Usage: mdwizard resolve <id> [message]

Marks a thread resolved. Do this after editing the file to address it. The
optional message is shown to the user as your closing reply; say what you
changed. The user sees a diff of the file between the comment and now.

The message is the rest of the line; quote it. Use "-" to read it from stdin.
` + clientFlags + `
Output: <thread>

Example:
  mdwizard resolve 3 "Changed it to September."
`

const urlUsage = `Usage: mdwizard url

Prints the URL of the running server, for the user to open in a browser.
` + clientFlags + `
Output: {"url": "...", "root": "..."}
`

const guideUsage = `Usage: mdwizard guide

Prints the full agent workflow: how to start, the loop, the JSON formats, the
exit codes, and how to edit safely while the user is editing too.
`

const guide = `MDWIZARD AGENT GUIDE

mdwizard lets a user review markdown files with you. They open the files in a
browser, edit them directly, and leave comments on selected text. You respond
to each comment by editing the file and resolving the thread, or by replying
with a question.

1. START

   mdwizard serve <dir>

   Serves every markdown file under <dir>. It prints a URL and keeps running,
   so start it in the background. Give the URL to the user; that is how they
   open the documents. "mdwizard url" prints it again.

   Every other command finds the server through <dir>/.mdwizard/, searching
   upward from the current directory. Run them from inside <dir>, or pass
   --dir <dir>.

2. THE LOOP

` + loop + `
   Repeat until the user says they are done. "wait" returns as soon as a
   comment or an answer arrives. With --timeout (a duration such as 90s or
   10m) it gives up after that long and exits 2; just call it again.

3. HANDLING A THREAD

   Each thread from "wait" tells you where the comment is and what was said:

     path        absolute path of the file
     start_line  first line of the commented text in that file, 1-based
     end_line    last line of it
     text        what the comment is attached to now; it follows edits, so
                 after the text is changed it differs from quote
     quote       the text as it was when the comment was made
     messages    the conversation, oldest first; the last one is the user's

   Then do one of:

   - Make the change in the file, and run
       mdwizard resolve <id> "what you changed"
   - If you need to know more, or disagree, run
       mdwizard reply <id> "your question"
     and go back to "wait". The thread stays open, and "wait" returns it
     again once the user has answered. Do not resolve a thread you have not
     addressed.

   The message to "resolve" is optional but the user sees it; say what you
   changed. Both commands print the thread as it now stands.

   If "outdated" is true the commented text has been deleted. start_line and
   end_line are 0 and "text" is empty; go by "quote" and the messages.

4. EDITING WHILE THE USER IS EDITING

   The user may be typing in the same file. mdwizard merges their edits with
   yours, and that works best when you:

   - Read the file again immediately before each edit. Do not edit from a
     copy you read earlier.
   - Make targeted edits (replace this text with that) in preference to
     rewriting the whole file. Any way of writing the file works, in place
     or by replacing it.
   - Expect the file to change after you write it. mdwizard writes the merged
     result back, and re-wraps paragraphs the user edited.
   - Leave the wrapping of lines you are not changing alone. Line breaks
     inside a paragraph are not part of the document as mdwizard sees it.

   Do not touch <dir>/.mdwizard/.

5. OUTPUT

   Commands print JSON on stdout. Errors go to stderr as plain text. Flags
   may come before or after the other arguments. A "wait" that times out
   still prints {"threads": []}.

   <thread>:
     {
       "id": 3,
       "file": "plan.md",                    relative to the served directory
       "path": "/home/me/docs/plan.md",
       "status": "open",                     "open" or "resolved"
       "awaiting_agent": true,               open, and the user spoke last
       "outdated": false,
       "start_line": 12,
       "end_line": 13,
       "text": "the third quarter",
       "quote": "the third quarter",
       "created_at": "2026-01-05T10:00:00Z",
       "resolved_at": null,
       "messages": [
         {"author": "user", "body": "Which month?", "at": "2026-01-05T10:00:00Z"}
       ]
     }

   wait, threads:           {"threads": [<thread>, ...]}
   show, reply, resolve:    <thread>
   url:                     {"url": "...", "root": "..."}

   Add --text to any of them for a plain-text rendering.

6. EXIT CODES

   0  success
   1  error; the message on stderr says what to do
   2  "wait" timed out with no threads waiting
   3  no server is running for this directory; start one with "mdwizard serve"

7. COMMANDS

   mdwizard serve [dir] [--addr host:port] [--wrap auto|off|<columns>]
   mdwizard wait [--timeout <duration>]
   mdwizard threads [--all] [--file <path>]
   mdwizard show <id>
   mdwizard reply <id> <message>
   mdwizard resolve <id> [message]
   mdwizard url
   mdwizard guide

   Each takes --help.
`

func runGuide(e *env, args []string) error {
	if len(args) > 0 && isHelp(args[0]) {
		fmt.Fprint(e.stdout, guideUsage)
		return nil
	}
	fmt.Fprint(e.stdout, guide)
	return nil
}
