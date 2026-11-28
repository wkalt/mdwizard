// Package cli is the mdwizard command line.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
)

// Exit codes. They are part of the interface and documented in the guide.
const (
	ExitOK       = 0
	ExitError    = 1
	ExitTimeout  = 2
	ExitNoServer = 3
)

// env is what a command runs with.
type env struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

type command struct {
	name    string
	summary string
	usage   string
	run     func(e *env, args []string) error
}

var commands []command

func init() {
	commands = []command{
		{"serve", "start the server and print the URL", serveUsage, runServe},
		{"wait", "block until threads need the agent", waitUsage, runWait},
		{"threads", "list threads", threadsUsage, runThreads},
		{"show", "show one thread in full", showUsage, runShow},
		{"reply", "reply to a thread without resolving it", replyUsage, runReply},
		{"resolve", "resolve a thread, optionally with a reply", resolveUsage, runResolve},
		{"url", "print the URL of the running server", urlUsage, runURL},
		{"guide", "the agent workflow, start to finish", guideUsage, runGuide},
	}
}

// exitError carries an exit code out of a command.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

// errHelp means the command printed its help and there is nothing more to do.
var errHelp = errors.New("help")

// Run executes the command line and returns the process exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	e := &env{stdin: stdin, stdout: stdout, stderr: stderr}
	if len(args) == 0 || isHelp(args[0]) {
		if len(args) > 1 {
			return e.helpFor(args[1])
		}
		fmt.Fprint(stdout, overview())
		return ExitOK
	}
	for _, c := range commands {
		if c.name == args[0] {
			return e.finish(c.run(e, args[1:]))
		}
	}
	fmt.Fprintf(stderr, "mdwizard: unknown command %q\n\n%s", args[0], overview())
	return ExitError
}

func isHelp(s string) bool {
	return s == "help" || s == "-h" || s == "--help"
}

func (e *env) helpFor(name string) int {
	for _, c := range commands {
		if c.name == name {
			fmt.Fprint(e.stdout, c.usage)
			return ExitOK
		}
	}
	fmt.Fprintf(e.stderr, "mdwizard: unknown command %q\n\n%s", name, overview())
	return ExitError
}

func (e *env) finish(err error) int {
	var ee *exitError
	switch {
	case err == nil, errors.Is(err, errHelp):
		return ExitOK
	case errors.As(err, &ee):
		if ee.msg != "" {
			fmt.Fprintf(e.stderr, "mdwizard: %s\n", ee.msg)
		}
		return ee.code
	}
	fmt.Fprintf(e.stderr, "mdwizard: %v\n", err)
	return ExitError
}

/*
parse reads flags from anywhere on the line, not only before the first
argument, and returns the arguments that are left. Agents put flags wherever
they like, and "reply 3 done --text" should not post "--text" as a message.
*/
func (e *env) parse(fs *flag.FlagSet, usage string, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var rest []string
	for {
		err := fs.Parse(args)
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(e.stdout, usage)
			return nil, errHelp
		}
		if err != nil {
			return nil, fmt.Errorf("%v\n\n%s", err, usage)
		}
		if fs.NArg() == 0 {
			return rest, nil
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
}
