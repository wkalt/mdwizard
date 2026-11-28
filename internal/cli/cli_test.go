package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/hub"
)

// result is what one CLI invocation produced.
type result struct {
	code   int
	stdout string
	stderr string
}

func mdw(args ...string) result {
	return runIn("", args...)
}

func runIn(stdin string, args ...string) result {
	var out, errOut bytes.Buffer
	code := Run(args, strings.NewReader(stdin), &out, &errOut)
	return result{code, out.String(), errOut.String()}
}

// syncBuffer is a buffer the server goroutine writes while the test reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type served struct {
	t      *testing.T
	dir    string
	stop   func()
	stdout *syncBuffer
	stderr *syncBuffer
	file   serverFile
}

// startServer runs "serve" in this process and waits until it is reachable.
func startServer(t *testing.T, dir, addr string) *served {
	s := &served{t: t, dir: dir, stdout: &syncBuffer{}, stderr: &syncBuffer{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, &env{stdout: s.stdout, stderr: s.stderr}, dir, addr, nil)
	}()
	var once sync.Once
	s.stop = func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("server did not stop")
			}
		})
	}
	t.Cleanup(s.stop)
	require.Eventually(t, func() bool {
		select {
		case err := <-done:
			require.NoError(t, err, "serve exited")
		default:
		}
		c, err := connect(dir)
		if err != nil {
			return false
		}
		s.file = c.server
		return true
	}, 5*time.Second, 10*time.Millisecond)
	return s
}

func docs(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

func (s *served) cookie() string {
	u, _ := url.Parse(s.file.URL)
	return "mdwizard_" + u.Port() + "=" + s.file.Token
}

// comment starts a thread the way the browser does, over the socket.
func (s *served) comment(path, quote, body string) {
	u, _ := url.Parse(s.file.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws://"+u.Host+"/api/ws?client=testtab", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {s.cookie()}, "Origin": {s.file.URL}},
	})
	require.NoError(s.t, err)
	defer conn.CloseNow()
	send := func(v any) {
		raw, _ := json.Marshal(v)
		require.NoError(s.t, conn.Write(ctx, websocket.MessageText, raw))
	}
	send(map[string]any{"t": "open", "path": path})
	doc := crdt.NewDoc("testtab")
	for {
		_, raw, err := conn.Read(ctx)
		require.NoError(s.t, err)
		var ev hub.Event
		require.NoError(s.t, json.Unmarshal(raw, &ev))
		if ev.Type == hub.EventThreads {
			return
		}
		if ev.Type != hub.EventDoc {
			continue
		}
		for _, op := range ev.State {
			doc.Apply(op)
		}
		at := strings.Index(doc.Text(), quote)
		require.GreaterOrEqual(s.t, at, 0)
		start, _ := doc.IDAt(at)
		end, _ := doc.IDAt(at + len(quote) - 1)
		send(map[string]any{"t": "comment", "path": path, "start": start, "end": end, "body": body})
	}
}

// userReply posts as the browser does: with the cookie.
func (s *served) userReply(id, action, body string) {
	raw, _ := json.Marshal(map[string]string{"body": body})
	req, _ := http.NewRequest("POST", s.file.URL+"/api/threads/"+id+"/"+action, bytes.NewReader(raw))
	req.Header.Set("Cookie", s.cookie())
	resp, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	resp.Body.Close()
	require.Equal(s.t, 200, resp.StatusCode)
}

func TestHelpNeedsNoServer(t *testing.T) {
	// No --dir: help must not look for a server at all.
	cases := [][]string{{}, {"help"}, {"--help"}, {"-h"}, {"guide"}, {"guide", "--help"}}
	for _, c := range commands {
		cases = append(cases, []string{c.name, "--help"}, []string{c.name, "-h"}, []string{"help", c.name})
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			r := mdw(args...)
			assert.Equal(t, ExitOK, r.code)
			assert.NotEmpty(t, r.stdout)
			assert.Empty(t, r.stderr)
		})
	}
	overview := mdw().stdout
	for _, c := range commands {
		assert.Contains(t, overview, c.name)
		assert.Contains(t, guide, "mdwizard "+c.name)
		assert.Contains(t, c.usage, "Usage: mdwizard "+c.name)
	}
	assert.Contains(t, overview, "mdwizard wait")
	assert.Contains(t, overview, "mdwizard resolve")

	r := mdw("frobnicate")
	assert.Equal(t, ExitError, r.code)
	assert.Contains(t, r.stderr, `unknown command "frobnicate"`)
}

func TestCommandsWithoutAServer(t *testing.T) {
	dir := t.TempDir()
	cases := [][]string{
		{"wait"}, {"threads"}, {"show", "1"}, {"reply", "1", "hi"}, {"resolve", "1"}, {"url"},
	}
	for _, args := range cases {
		t.Run(args[0], func(t *testing.T) {
			r := mdw(append(args, "--dir", dir)...)
			assert.Equal(t, ExitNoServer, r.code)
			assert.Contains(t, r.stderr, `mdwizard serve <dir>`)
			assert.Empty(t, r.stdout)
		})
	}
}

func TestUsageErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"show without id", []string{"show"}, "missing thread id"},
		{"show with a non-number", []string{"show", "abc"}, `"abc" is not a thread id`},
		{"reply without message", []string{"reply", "1"}, "missing message"},
		{"unknown flag", []string{"threads", "--nope"}, "flag provided but not defined"},
		{"bad wrap", []string{"serve", "--wrap", "wide"}, "--wrap takes"},
		{"serve on a file", []string{"serve", filepath.Join(dir, "nope")}, "failed to open"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := c.args
			if args[0] != "serve" {
				args = append(args, "--dir", dir)
			}
			r := mdw(args...)
			assert.Equal(t, ExitError, r.code)
			assert.Contains(t, r.stderr, c.want)
		})
	}
}

func TestFirstRunCreatesStateAndTouchesNoDocument(t *testing.T) {
	content := "# Title\n\nWrapped\ntext here.\r\n"
	dir := docs(t, map[string]string{"a.md": content, "sub/b.md": "b"})
	before, _ := os.Stat(filepath.Join(dir, "a.md"))
	s := startServer(t, dir, "127.0.0.1:0")

	for _, name := range []string{"mdwizard.db", ".gitignore", "server.json"} {
		assert.FileExists(t, filepath.Join(dir, ".mdwizard", name))
	}
	ignore, _ := os.ReadFile(filepath.Join(dir, ".mdwizard", ".gitignore"))
	assert.Equal(t, "*\n", string(ignore))
	info, _ := os.Stat(filepath.Join(dir, ".mdwizard", "server.json"))
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	after, _ := os.Stat(filepath.Join(dir, "a.md"))
	assert.Equal(t, before.ModTime(), after.ModTime())
	raw, _ := os.ReadFile(filepath.Join(dir, "a.md"))
	assert.Equal(t, content, string(raw))

	assert.Contains(t, s.stdout.String(), "URL:   http://127.0.0.1:")
	assert.Contains(t, s.stdout.String(), "mdwizard guide")
	assert.Empty(t, s.stderr.String(), "no warning on loopback")

	s.stop()
	assert.NoFileExists(t, filepath.Join(dir, ".mdwizard", "server.json"), "removed on shutdown")
}

func TestListeningBeyondLoopbackWarns(t *testing.T) {
	s := startServer(t, docs(t, nil), "0.0.0.0:0")
	assert.Contains(t, s.stderr.String(), "warning: listening on")
	assert.Contains(t, s.file.URL, "127.0.0.1", "the CLI still talks to it locally")
}

func TestOneServerPerDirectory(t *testing.T) {
	dir := docs(t, map[string]string{"a.md": "x\n"})
	startServer(t, dir, "127.0.0.1:0")
	err := serve(context.Background(), &env{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}, dir, "127.0.0.1:0", nil)
	assert.ErrorContains(t, err, "already running")
}

func TestStaleServerFile(t *testing.T) {
	dir := docs(t, map[string]string{"a.md": "x\n"})
	state := filepath.Join(dir, ".mdwizard")
	require.NoError(t, os.MkdirAll(state, 0o700))
	stale, _ := json.Marshal(serverFile{URL: "http://127.0.0.1:1", Token: "old", PID: 999999, Root: dir})
	require.NoError(t, os.WriteFile(filepath.Join(state, "server.json"), stale, 0o600))

	r := mdw("threads", "--dir", dir)
	assert.Equal(t, ExitNoServer, r.code)
	assert.Contains(t, r.stderr, "is not running")

	s := startServer(t, dir, "127.0.0.1:0")
	assert.NotEqual(t, "old", s.file.Token, "a new server replaces the stale file")
	assert.Equal(t, ExitOK, mdw("threads", "--dir", dir).code)
}

func TestRestartKeepsTokenAndPort(t *testing.T) {
	dir := docs(t, map[string]string{"a.md": "x\n"})
	first := startServer(t, dir, "127.0.0.1:0")
	was := first.file
	first.stop()

	second := startServer(t, dir, "127.0.0.1:0")
	assert.Equal(t, was.URL, second.file.URL, "an open tab can find the server again")
	assert.Equal(t, was.Token, second.file.Token, "and its cookie is still good")
	info, err := os.Stat(filepath.Join(dir, ".mdwizard", "session.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	other := startServer(t, docs(t, nil), "127.0.0.1:0")
	assert.NotEqual(t, was.Token, other.file.Token, "each directory has its own token")
}

/*
TestServerFileForAnotherRootIsNotTrusted covers a port that was reused: the
address answers, but it is not the server this directory's file describes.
*/
func TestServerFileForAnotherRootIsNotTrusted(t *testing.T) {
	real := startServer(t, docs(t, map[string]string{"a.md": "x\n"}), "127.0.0.1:0")
	other := docs(t, nil)
	require.NoError(t, os.MkdirAll(filepath.Join(other, ".mdwizard"), 0o700))
	forged := real.file
	forged.Root = other
	raw, _ := json.Marshal(forged)
	require.NoError(t, os.WriteFile(filepath.Join(other, ".mdwizard", "server.json"), raw, 0o600))
	assert.Equal(t, ExitNoServer, mdw("threads", "--dir", other).code)
}

// shape is the thread format the guide documents, decoded strictly.
type shape struct {
	ID            int64   `json:"id"`
	File          string  `json:"file"`
	Path          string  `json:"path"`
	Status        string  `json:"status"`
	AwaitingAgent bool    `json:"awaiting_agent"`
	Outdated      bool    `json:"outdated"`
	StartLine     int     `json:"start_line"`
	EndLine       int     `json:"end_line"`
	Text          string  `json:"text"`
	Quote         string  `json:"quote"`
	CreatedAt     string  `json:"created_at"`
	ResolvedAt    *string `json:"resolved_at"`
	Messages      []struct {
		Author string `json:"author"`
		Body   string `json:"body"`
		At     string `json:"at"`
	} `json:"messages"`
}

func strict(t *testing.T, raw string, v any) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(v), raw)
}

func threadsOf(t *testing.T, raw string) []shape {
	var out struct {
		Threads []shape `json:"threads"`
	}
	strict(t, raw, &out)
	require.NotNil(t, out.Threads, "threads is always an array")
	return out.Threads
}

func TestReviewLoop(t *testing.T) {
	doc := "# Plan\n\nThe launch is planned for the\nthird quarter of next year.\n\nBudget is two million.\n"
	dir := docs(t, map[string]string{"notes/plan.md": doc})
	s := startServer(t, dir, "127.0.0.1:0")
	sub := filepath.Join(dir, "notes")

	r := mdw("wait", "--timeout", "150ms", "--dir", dir)
	assert.Equal(t, ExitTimeout, r.code, "nothing is waiting")
	assert.Empty(t, threadsOf(t, r.stdout))

	waiting := make(chan result, 1)
	go func() { waiting <- mdw("wait", "--dir", sub) }()
	time.Sleep(100 * time.Millisecond)
	s.comment("notes/plan.md", "third quarter", "Which month?")
	var got result
	select {
	case got = <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("wait did not return")
	}
	require.Equal(t, ExitOK, got.code, got.stderr)
	threads := threadsOf(t, got.stdout)
	require.Len(t, threads, 1)
	th := threads[0]
	assert.Equal(t, "notes/plan.md", th.File)
	assert.Equal(t, filepath.Join(s.file.Root, "notes", "plan.md"), th.Path)
	assert.Equal(t, []int{4, 4}, []int{th.StartLine, th.EndLine})
	assert.Equal(t, "third quarter", th.Text)
	assert.Equal(t, "open", th.Status)
	assert.True(t, th.AwaitingAgent)
	require.Len(t, th.Messages, 1)
	assert.Equal(t, "user", th.Messages[0].Author)
	assert.Equal(t, "Which month?", th.Messages[0].Body)
	_, err := time.Parse(time.RFC3339, th.CreatedAt)
	assert.NoError(t, err)

	t.Run("the guide documents every field of a thread", func(t *testing.T) {
		var fields map[string]any
		require.NoError(t, json.Unmarshal([]byte(mdw("show", "1", "--dir", dir).stdout), &fields))
		for key := range fields {
			assert.Contains(t, guide, `"`+key+`"`)
		}
	})

	r = mdw("reply", "1", "Calendar", "or", "fiscal?", "--dir", dir)
	require.Equal(t, ExitOK, r.code, r.stderr)
	var replied shape
	strict(t, r.stdout, &replied)
	assert.False(t, replied.AwaitingAgent)
	assert.Equal(t, "Calendar or fiscal?", replied.Messages[1].Body)
	assert.Equal(t, "agent", replied.Messages[1].Author)

	r = mdw("wait", "--timeout", "150ms", "--dir", dir)
	assert.Equal(t, ExitTimeout, r.code, "not returned again after the agent replied")

	s.userReply("1", "reply", "Calendar.")
	r = mdw("wait", "--timeout", "5s", "--dir", dir)
	require.Equal(t, ExitOK, r.code)
	assert.Len(t, threadsOf(t, r.stdout)[0].Messages, 3)

	edited := strings.Replace(doc, "third quarter", "month of September", 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes", "plan.md"), []byte(edited), 0o644))
	r = runIn("Changed it to September.\n", "resolve", "#1", "-", "--dir", dir)
	require.Equal(t, ExitOK, r.code, r.stderr)
	var resolved shape
	strict(t, r.stdout, &resolved)
	assert.Equal(t, "resolved", resolved.Status)
	assert.NotNil(t, resolved.ResolvedAt)
	assert.Equal(t, "Changed it to September.", resolved.Messages[3].Body)

	assert.Equal(t, ExitTimeout, mdw("wait", "--timeout", "150ms", "--dir", dir).code)
	assert.Empty(t, threadsOf(t, mdw("threads", "--dir", dir).stdout))
	assert.Len(t, threadsOf(t, mdw("threads", "--all", "--file", "notes/plan.md", "--dir", dir).stdout), 1)

	s.userReply("1", "reopen", "Say which year.")
	r = mdw("wait", "--timeout", "5s", "--dir", dir)
	require.Equal(t, ExitOK, r.code, "returned again once reopened with a message")
	assert.Equal(t, "Say which year.", threadsOf(t, r.stdout)[0].Messages[4].Body)

	text := mdw("show", "1", "--text", "--dir", dir).stdout
	assert.Contains(t, text, "#1 notes/plan.md:4 [open, awaiting agent]")
	assert.Contains(t, text, "user: Say which year.")

	r = mdw("show", "42", "--dir", dir)
	assert.Equal(t, ExitError, r.code)
	assert.Contains(t, r.stderr, "no such thread")

	var link struct{ URL, Root string }
	strict(t, mdw("url", "--dir", sub).stdout, &link)
	assert.Contains(t, link.URL, "/?token="+s.file.Token)
	assert.Equal(t, s.file.Root, link.Root)
}
