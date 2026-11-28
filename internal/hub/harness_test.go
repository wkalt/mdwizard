package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/store"
)

// env is a served directory with a hub over it. Files are written only when
// a test calls Flush, so nothing depends on timing.
type env struct {
	t    *testing.T
	root string
	db   *store.DB
	hub  *Hub
	now  time.Time
	wrap *int
}

func newEnv(t *testing.T, files map[string]string) *env {
	e := &env{t: t, root: t.TempDir(), now: time.Unix(1_700_000_000, 0)}
	for name, content := range files {
		e.put(name, content)
	}
	e.start()
	t.Cleanup(func() { e.db.Close() })
	return e
}

func (e *env) start() {
	require.NoError(e.t, os.MkdirAll(filepath.Join(e.root, ".mdwizard"), 0o755))
	db, err := store.Open(filepath.Join(e.root, ".mdwizard", "mdwizard.db"))
	require.NoError(e.t, err)
	e.db = db
	e.hub, err = New(Config{
		Root: e.root, DB: db, Wrap: e.wrap, WriteDelay: time.Hour,
		Now: func() time.Time { return e.now },
	})
	require.NoError(e.t, err)
	require.NoError(e.t, e.hub.Scan())
}

// restart simulates the process being killed: nothing is flushed or closed.
func (e *env) restart() {
	require.NoError(e.t, e.db.Close())
	e.start()
}

func (e *env) put(name, content string) {
	path := filepath.Join(e.root, name)
	require.NoError(e.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(e.t, os.WriteFile(path, []byte(content), 0o644))
}

func (e *env) read(name string) string {
	raw, err := os.ReadFile(filepath.Join(e.root, name))
	require.NoError(e.t, err)
	return string(raw)
}

// agent writes a file the way an agent does, then lets the hub see it.
func (e *env) agent(name, content string) {
	e.put(name, content)
	require.NoError(e.t, e.hub.FileChanged(name))
}

func (e *env) flush() {
	require.NoError(e.t, e.hub.Flush())
}

func (e *env) text(name string) string {
	text, err := e.hub.Text(name)
	require.NoError(e.t, err)
	return text
}

func (e *env) versions(name string) []store.Version {
	vs, err := e.hub.Versions(name)
	require.NoError(e.t, err)
	return vs
}

func (e *env) content(id int64) string {
	c, err := e.hub.VersionContent(id)
	require.NoError(e.t, err)
	return c
}

// browser is a replica connected to the hub the way a tab is.
type browser struct {
	e    *env
	sub  *Subscriber
	doc  *crdt.Doc
	path string
	next int64
}

func (e *env) browser(id, path string) *browser {
	b := &browser{e: e, sub: e.hub.Subscribe(id), doc: crdt.NewDoc(id), path: path}
	ev, err := e.hub.Open(b.sub, path, 0)
	require.NoError(e.t, err)
	for _, op := range ev.State {
		b.doc.Apply(op)
	}
	return b
}

// pump applies everything the hub has sent.
func (b *browser) pump() {
	for {
		select {
		case ev := <-b.sub.C:
			if ev.Type == EventOps && ev.Path == b.path {
				for _, op := range ev.Batch.Ops {
					b.doc.Apply(op)
				}
			}
		default:
			return
		}
	}
}

func (b *browser) send(ops []crdt.Op) {
	b.next++
	require.NoError(b.e.t, b.e.hub.ApplyOps(b.sub, b.path, ops, b.next))
}

// replace swaps the first occurrence of old for new, as local edits.
func (b *browser) replace(old, new string) {
	ops := b.edit(old, new)
	b.send(ops)
}

// edit makes the change locally without sending it.
func (b *browser) edit(old, new string) []crdt.Op {
	text := b.doc.Text()
	at := strings.Index(text, old)
	require.GreaterOrEqual(b.e.t, at, 0, "%q not in %q", old, text)
	pos := diff.Units(text[:at])
	ops := b.doc.Delete(pos, diff.Units(old))
	if op, ok := b.doc.Insert(pos, new); ok {
		ops = append(ops, op)
	}
	return ops
}

// comment starts a thread on the first occurrence of quote.
func (b *browser) comment(quote, body string) int64 {
	text := b.doc.Text()
	at := strings.Index(text, quote)
	require.GreaterOrEqual(b.e.t, at, 0)
	lo := diff.Units(text[:at])
	start, _ := b.doc.IDAt(lo)
	end, _ := b.doc.IDAt(lo + diff.Units(quote) - 1)
	id, err := b.e.hub.CreateThread(NewThread{Path: b.path, Start: start, End: end, Body: body})
	require.NoError(b.e.t, err)
	return id
}

func (e *env) thread(id int64) ThreadView {
	v, err := e.hub.Thread(id)
	require.NoError(e.t, err)
	return v
}
