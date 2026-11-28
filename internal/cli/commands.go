package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// common are the flags every client command takes.
type common struct {
	dir  string
	text bool
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.dir, "dir", ".", "")
	fs.BoolVar(&c.text, "text", false, "")
}

// poll is how long one request to the server waits. Short enough that a
// vanished server is noticed, long enough not to be busy.
const poll = 25 * time.Second

func runWait(e *env, args []string) error {
	var c common
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	c.register(fs)
	timeout := fs.Duration("timeout", 0, "")
	if _, err := e.parse(fs, waitUsage, args); err != nil {
		return err
	}
	cl, err := connect(c.dir)
	if err != nil {
		return err
	}
	var deadline time.Time
	if *timeout > 0 {
		deadline = time.Now().Add(*timeout)
	}
	for {
		step := poll
		if !deadline.IsZero() {
			step = min(poll, time.Until(deadline))
		}
		var out apiThreads
		path := "/api/wait?timeout=" + strconv.FormatFloat(max(step.Seconds(), 0), 'f', 3, 64)
		if err := cl.call("GET", path, nil, &out); err != nil {
			return err
		}
		if len(out.Threads) > 0 {
			return printThreads(e.stdout, presentAll(out.Threads, cl.server.Root), c.text)
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			_ = printThreads(e.stdout, []thread{}, c.text)
			return &exitError{code: ExitTimeout}
		}
	}
}

func runThreads(e *env, args []string) error {
	var c common
	fs := flag.NewFlagSet("threads", flag.ContinueOnError)
	c.register(fs)
	all := fs.Bool("all", false, "")
	file := fs.String("file", "", "")
	if _, err := e.parse(fs, threadsUsage, args); err != nil {
		return err
	}
	cl, err := connect(c.dir)
	if err != nil {
		return err
	}
	q := url.Values{}
	if *all {
		q.Set("all", "1")
	}
	if *file != "" {
		q.Set("path", *file)
	}
	var out apiThreads
	if err := cl.call("GET", "/api/threads?"+q.Encode(), nil, &out); err != nil {
		return err
	}
	return printThreads(e.stdout, presentAll(out.Threads, cl.server.Root), c.text)
}

// threadID reads the thread id that leads a command's arguments.
func threadID(rest []string, usage string) (int64, error) {
	if len(rest) == 0 {
		return 0, fmt.Errorf("missing thread id\n\n%s", usage)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(rest[0], "#"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a thread id\n\n%s", rest[0], usage)
	}
	return id, nil
}

func runShow(e *env, args []string) error {
	var c common
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	c.register(fs)
	rest, err := e.parse(fs, showUsage, args)
	if err != nil {
		return err
	}
	id, err := threadID(rest, showUsage)
	if err != nil {
		return err
	}
	cl, err := connect(c.dir)
	if err != nil {
		return err
	}
	var out apiThread
	if err := cl.call("GET", fmt.Sprintf("/api/threads/%d", id), nil, &out); err != nil {
		return err
	}
	return printThread(e.stdout, present(out, cl.server.Root), c.text)
}

// message joins the words after the id, or reads stdin when given "-".
func (e *env) message(rest []string) (string, error) {
	if len(rest) == 1 && rest[0] == "-" {
		raw, err := io.ReadAll(e.stdin)
		if err != nil {
			return "", fmt.Errorf("failed to read message from stdin: %w", err)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return strings.TrimSpace(strings.Join(rest, " ")), nil
}

// post runs reply and resolve, which differ only in endpoint and in whether
// a message is required.
func (e *env) post(name, usage, action string, needBody bool, args []string) error {
	var c common
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	c.register(fs)
	rest, err := e.parse(fs, usage, args)
	if err != nil {
		return err
	}
	id, err := threadID(rest, usage)
	if err != nil {
		return err
	}
	body, err := e.message(rest[1:])
	if err != nil {
		return err
	}
	if needBody && body == "" {
		return errors.New("missing message\n\n" + usage)
	}
	cl, err := connect(c.dir)
	if err != nil {
		return err
	}
	var out apiThread
	path := fmt.Sprintf("/api/threads/%d/%s", id, action)
	if err := cl.call("POST", path, map[string]string{"body": body}, &out); err != nil {
		return err
	}
	return printThread(e.stdout, present(out, cl.server.Root), c.text)
}

func runReply(e *env, args []string) error {
	return e.post("reply", replyUsage, "reply", true, args)
}

func runResolve(e *env, args []string) error {
	return e.post("resolve", resolveUsage, "resolve", false, args)
}

func runURL(e *env, args []string) error {
	var c common
	fs := flag.NewFlagSet("url", flag.ContinueOnError)
	c.register(fs)
	if _, err := e.parse(fs, urlUsage, args); err != nil {
		return err
	}
	cl, err := connect(c.dir)
	if err != nil {
		return err
	}
	link := cl.server.URL + "/?token=" + cl.server.Token
	if c.text {
		fmt.Fprintln(e.stdout, link)
		return nil
	}
	return printJSON(e.stdout, map[string]string{"url": link, "root": cl.server.Root})
}
