package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/hub"
	"github.com/wkalt/mdwizard/internal/store"
)

const token = "test-token"

type fixture struct {
	t    *testing.T
	root string
	hub  *hub.Hub
	base string
	host string
}

func start(t *testing.T, files map[string]string) *fixture {
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	h, err := hub.New(hub.Config{Root: root, DB: db, WriteDelay: 20 * time.Millisecond})
	require.NoError(t, err)
	require.NoError(t, h.Scan())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	assets := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}
	srv := &http.Server{Handler: New(Config{Hub: h, Token: token, Listener: ln, Assets: assets}).Handler()}
	go srv.Serve(ln)
	t.Cleanup(func() {
		srv.Close()
		h.Close()
		db.Close()
	})
	return &fixture{t: t, root: h.Root(), hub: h, base: "http://" + ln.Addr().String(), host: ln.Addr().String()}
}

type request struct {
	method, path string
	bearer       string
	cookie       string
	host         string
	origin       string
	body         string
}

func (f *fixture) do(r request) (int, string) {
	if r.method == "" {
		r.method = "GET"
	}
	req, err := http.NewRequest(r.method, f.base+r.path, strings.NewReader(r.body))
	require.NoError(f.t, err)
	if r.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
	}
	if r.cookie != "" {
		_, port, _ := net.SplitHostPort(f.host)
		req.AddCookie(&http.Cookie{Name: "mdwizard_" + port, Value: r.cookie})
	}
	if r.host != "" {
		req.Host = r.host
	}
	if r.origin != "" {
		req.Header.Set("Origin", r.origin)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	require.NoError(f.t, err)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestEveryAPIRouteNeedsTheToken(t *testing.T) {
	f := start(t, map[string]string{"a.md": "hello\n"})
	routes := []request{
		{path: "/api/ping"},
		{path: "/api/tree"},
		{path: "/api/threads"},
		{path: "/api/threads/1"},
		{method: "POST", path: "/api/threads/1/reply", body: `{"body":"x"}`},
		{method: "POST", path: "/api/threads/1/resolve", body: `{}`},
		{method: "POST", path: "/api/threads/1/reopen", body: `{}`},
		{path: "/api/wait?timeout=0"},
		{path: "/api/versions?path=a.md"},
		{path: "/api/versions/1"},
		{method: "POST", path: "/api/versions/1/restore"},
		{path: "/api/diff?a=1&b=1"},
		{path: "/api/ws?client=abcdef"},
		{path: "/files/x.png"},
	}
	for _, r := range routes {
		t.Run(r.method+" "+r.path, func(t *testing.T) {
			status, _ := f.do(r)
			assert.Equal(t, http.StatusUnauthorized, status, "no token")
			wrong := r
			wrong.bearer = "not-the-token"
			status, _ = f.do(wrong)
			assert.Equal(t, http.StatusUnauthorized, status, "wrong bearer")
			wrong = r
			wrong.cookie = "not-the-token"
			status, _ = f.do(wrong)
			assert.Equal(t, http.StatusUnauthorized, status, "wrong cookie")
			ok := r
			ok.bearer = token
			status, _ = f.do(ok)
			assert.NotEqual(t, http.StatusUnauthorized, status, "right token")
		})
	}
}

func TestHostAndOrigin(t *testing.T) {
	f := start(t, map[string]string{"a.md": "hello\n"})
	_, port, _ := net.SplitHostPort(f.host)
	cases := []struct {
		name   string
		host   string
		origin string
		want   int
	}{
		{"loopback address", "127.0.0.1:" + port, "", 200},
		{"localhost", "localhost:" + port, "", 200},
		{"same origin", "", "http://127.0.0.1:" + port, 200},
		{"localhost origin", "", "http://localhost:" + port, 200},
		{"foreign host, as in dns rebinding", "evil.example:" + port, "", 403},
		{"foreign host without port", "evil.example", "", 403},
		{"right name, wrong port", "localhost:1", "", 403},
		{"another address of this machine", "192.168.1.5:" + port, "", 403},
		{"foreign origin", "", "http://evil.example", 403},
		{"foreign origin on another local port", "", "http://127.0.0.1:1", 403},
		{"https origin", "", "https://127.0.0.1:" + port, 403},
		{"null origin", "", "null", 403},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, r := range []request{
				{path: "/api/tree", bearer: token},
				{method: "POST", path: "/api/threads/1/reply", bearer: token, body: `{"body":"x"}`},
				{path: "/", cookie: token},
			} {
				r.host, r.origin = c.host, c.origin
				status, _ := f.do(r)
				if c.want == 403 {
					assert.Equal(t, 403, status, r.path)
				} else {
					assert.NotEqual(t, 403, status, r.path)
				}
			}
		})
	}
}

func TestHostSetWhenListeningEverywhere(t *testing.T) {
	h := newHostSet(&net.TCPAddr{IP: net.IPv4zero, Port: 8000})
	cases := []struct {
		host string
		want bool
	}{
		{"127.0.0.1:8000", true},
		{"192.168.1.5:8000", true},
		{"[::1]:8000", true},
		{"localhost:8000", true},
		{"evil.example:8000", false},
		{"192.168.1.5:9000", false},
	}
	for _, c := range cases {
		t.Run(c.host, func(t *testing.T) {
			assert.Equal(t, c.want, h.allows(c.host))
		})
	}
}

func TestTokenExchange(t *testing.T) {
	f := start(t, nil)
	status, _ := f.do(request{path: "/?token=wrong"})
	assert.Equal(t, 401, status)

	req, _ := http.NewRequest("GET", f.base+"/?token="+token, nil)
	resp, err := http.DefaultTransport.RoundTrip(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusFound, resp.StatusCode)
	assert.Equal(t, "/", resp.Header.Get("Location"), "the token leaves the address bar")
	require.Len(t, resp.Cookies(), 1)
	c := resp.Cookies()[0]
	assert.True(t, c.HttpOnly)
	assert.Equal(t, http.SameSiteStrictMode, c.SameSite)
	assert.Equal(t, token, c.Value)

	status, body := f.do(request{path: "/"})
	assert.Equal(t, 200, status)
	assert.Contains(t, body, "app")
}

func TestFilesAreConfinedToImagesUnderTheRoot(t *testing.T) {
	f := start(t, map[string]string{"a.md": "x\n", "img/pic.png": "PNG", "evil.svg": "<svg onload='x'/>", "notes.txt": "t"})
	outside := filepath.Join(t.TempDir(), "secret.png")
	require.NoError(t, os.WriteFile(outside, []byte("TOPSECRET"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(f.root, "link.png")))
	require.NoError(t, os.Symlink(filepath.Dir(outside), filepath.Join(f.root, "linkdir")))
	cases := []struct {
		name string
		path string
		want int
	}{
		{"image", "/files/img/pic.png", 200},
		{"svg", "/files/evil.svg", 200},
		{"markdown is not served raw", "/files/a.md", 403},
		{"other file", "/files/notes.txt", 403},
		{"the database", "/files/.mdwizard/mdwizard.db", 403},
		{"encoded traversal", "/files/img/..%2f..%2fsecret.png", 403},
		{"symlink out of the root", "/files/link.png", 403},
		{"through a symlinked directory", "/files/linkdir/secret.png", 403},
		{"missing image", "/files/nope.png", 404},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := f.do(request{path: c.path, bearer: token})
			assert.Equal(t, c.want, status, body)
			assert.NotContains(t, body, "TOPSECRET")
		})
	}
	req, _ := http.NewRequest("GET", f.base+"/files/evil.svg", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Contains(t, resp.Header.Get("Content-Security-Policy"), "sandbox", "an svg opened directly cannot run script")
}

func TestDocumentPathsOverTheAPI(t *testing.T) {
	f := start(t, map[string]string{"a.md": "x\n"})
	for _, p := range []string{"../a.md", "/etc/passwd", ".mdwizard/x.md", "a.txt"} {
		status, _ := f.do(request{path: "/api/versions?path=" + p, bearer: token})
		assert.Equal(t, 403, status, p)
	}
}

// tab is a browser tab at the protocol level.
type tab struct {
	t    *testing.T
	conn *websocket.Conn
	doc  *crdt.Doc
}

func (f *fixture) tab(client string) *tab {
	_, port, _ := net.SplitHostPort(f.host)
	conn, _, err := websocket.Dial(context.Background(), "ws://"+f.host+"/api/ws?client="+client, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": {"mdwizard_" + port + "=" + token}, "Origin": {f.base}},
	})
	require.NoError(f.t, err)
	conn.SetReadLimit(maxMessage)
	f.t.Cleanup(func() { conn.CloseNow() })
	return &tab{t: f.t, conn: conn, doc: crdt.NewDoc(client)}
}

func (tb *tab) send(msg any) {
	raw, err := json.Marshal(msg)
	require.NoError(tb.t, err)
	require.NoError(tb.t, tb.conn.Write(context.Background(), websocket.MessageText, raw))
}

// next reads events, applying document changes, until one of type want.
func (tb *tab) next(want string) hub.Event {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		_, raw, err := tb.conn.Read(ctx)
		require.NoError(tb.t, err, "waiting for %s", want)
		var ev hub.Event
		require.NoError(tb.t, json.Unmarshal(raw, &ev))
		for _, op := range ev.State {
			tb.doc.Apply(op)
		}
		if ev.Batch != nil {
			for _, op := range ev.Batch.Ops {
				tb.doc.Apply(op)
			}
		}
		if ev.Type == want {
			return ev
		}
	}
}

func TestSocketSync(t *testing.T) {
	f := start(t, map[string]string{"a.md": "hello world\n"})
	one, two := f.tab("tabone"), f.tab("tabtwo")
	one.send(map[string]any{"t": "open", "path": "a.md"})
	two.send(map[string]any{"t": "open", "path": "a.md"})
	one.next(hub.EventDoc)
	two.next(hub.EventDoc)
	assert.Equal(t, "hello world\n", one.doc.Text())

	op, _ := one.doc.Insert(5, ",")
	one.send(map[string]any{"t": "ops", "path": "a.md", "ops": []crdt.Op{op}, "id": 7})
	echo := one.next(hub.EventOps)
	assert.Equal(t, "tabone", echo.Batch.Origin)
	assert.Equal(t, int64(7), echo.Batch.ID, "the sender learns its batch was stored")
	two.next(hub.EventOps)
	assert.Equal(t, "hello, world\n", two.doc.Text(), "two tabs converge")

	assert.Eventually(t, func() bool {
		raw, _ := os.ReadFile(filepath.Join(f.root, "a.md"))
		return string(raw) == "hello, world\n"
	}, 2*time.Second, 10*time.Millisecond, "the edit reaches the file")

	require.NoError(t, os.WriteFile(filepath.Join(f.root, "a.md"), []byte("hello, world!\n"), 0o644))
	require.NoError(t, f.hub.FileChanged("a.md"))
	one.next(hub.EventOps)
	assert.Equal(t, "hello, world!\n", one.doc.Text(), "an agent write reaches the tab")

	start, _ := one.doc.IDAt(0)
	end, _ := one.doc.IDAt(4)
	one.send(map[string]any{"t": "comment", "path": "a.md", "start": start, "end": end, "body": "Too informal"})
	one.next(hub.EventThreads)
	status, body := f.do(request{path: "/api/threads", bearer: token})
	assert.Equal(t, 200, status)
	assert.Contains(t, body, `"quote":"hello"`)
	assert.Contains(t, body, `"author":"user"`)
}

func TestSocketRefusals(t *testing.T) {
	f := start(t, map[string]string{"a.md": "hello\n"})
	_, port, _ := net.SplitHostPort(f.host)
	cookie := http.Header{"Cookie": {"mdwizard_" + port + "=" + token}}
	cases := []struct {
		name   string
		url    string
		header http.Header
	}{
		{"no token", "/api/ws?client=abcdef", http.Header{}},
		{"foreign origin with the token", "/api/ws?client=abcdef", http.Header{"Cookie": cookie["Cookie"], "Origin": {"http://evil.example"}}},
		{"reserved client id", "/api/ws?client=server", cookie},
		{"malformed client id", "/api/ws?client=A%20B", cookie},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, resp, err := websocket.Dial(context.Background(), "ws://"+f.host+c.url, &websocket.DialOptions{HTTPHeader: c.header})
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.GreaterOrEqual(t, resp.StatusCode, 400)
		})
	}

	tb := f.tab("tabone")
	tb.send(map[string]any{"t": "open", "path": "../outside.md"})
	_, raw, err := tb.conn.Read(context.Background())
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"t":"error"`)
}

func TestThreadEndpointsAttributeAuthorByCredential(t *testing.T) {
	f := start(t, map[string]string{"a.md": "hello world\n"})
	tb := f.tab("tabone")
	tb.send(map[string]any{"t": "open", "path": "a.md"})
	tb.next(hub.EventDoc)
	start, _ := tb.doc.IDAt(0)
	end, _ := tb.doc.IDAt(4)
	tb.send(map[string]any{"t": "comment", "path": "a.md", "start": start, "end": end, "body": "first"})
	tb.next(hub.EventThreads)

	status, _ := f.do(request{method: "POST", path: "/api/threads/1/reply", bearer: token, body: `{"body":"from the cli"}`})
	assert.Equal(t, 200, status)
	status, _ = f.do(request{method: "POST", path: "/api/threads/1/reply", cookie: token, body: `{"body":"from the browser"}`})
	assert.Equal(t, 200, status)
	status, body := f.do(request{path: "/api/threads/1", bearer: token})
	assert.Equal(t, 200, status)
	var view hub.ThreadView
	require.NoError(t, json.Unmarshal([]byte(body), &view))
	var who []string
	for _, m := range view.Messages {
		who = append(who, fmt.Sprintf("%s:%s", m.Author, m.Body))
	}
	assert.Equal(t, []string{"user:first", "agent:from the cli", "user:from the browser"}, who)

	status, _ = f.do(request{method: "POST", path: "/api/threads/1/reply", bearer: token, body: `not json`})
	assert.Equal(t, 400, status)
	status, _ = f.do(request{path: "/api/threads/99", bearer: token})
	assert.Equal(t, 404, status)
}
