package watch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recorder struct {
	root string
	mu   sync.Mutex
	seen []string
}

func (r *recorder) add(s string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, s)
	return nil
}

func (r *recorder) FileChanged(rel string) error {
	raw, _ := os.ReadFile(filepath.Join(r.root, rel))
	return r.add("changed " + rel + " " + string(raw))
}
func (r *recorder) FileRemoved(rel string) error { return r.add("removed " + rel) }
func (r *recorder) DirRemoved(rel string) error  { return r.add("dir-removed " + rel) }

func (r *recorder) events() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

func start(t *testing.T) (string, *recorder) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sub"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".hidden"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.md"), []byte("a"), 0o644))
	rec := &recorder{root: root}
	w, err := New(Options{
		Root: root, Sink: rec,
		Accept: func(n string) bool { return strings.HasSuffix(n, ".md") },
		Skip:   func(n string) bool { return strings.HasPrefix(n, ".") },
		Report: func(err error) { t.Errorf("watcher: %v", err) },
	})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go w.Run(ctx)
	return root, rec
}

func TestWatcher(t *testing.T) {
	cases := []struct {
		name string
		act  func(root string)
		want []string
	}{
		{"write", func(root string) {
			os.WriteFile(filepath.Join(root, "a.md"), []byte("new"), 0o644)
		}, []string{"changed a.md new"}},
		{"several writes become one report", func(root string) {
			for _, s := range []string{"1", "12", "123"} {
				os.WriteFile(filepath.Join(root, "a.md"), []byte(s), 0o644)
			}
		}, []string{"changed a.md 123"}},
		{"rename over the file", func(root string) {
			tmp := filepath.Join(root, "a.md.tmp")
			os.WriteFile(tmp, []byte("renamed"), 0o644)
			os.Rename(tmp, filepath.Join(root, "a.md"))
		}, []string{"changed a.md renamed"}},
		{"truncate, pause, rewrite is one report of the final content", func(root string) {
			f, _ := os.OpenFile(filepath.Join(root, "a.md"), os.O_WRONLY|os.O_TRUNC, 0o644)
			time.Sleep(120 * time.Millisecond)
			f.WriteString("rewritten")
			f.Close()
		}, []string{"changed a.md rewritten"}},
		{"slow rewrite in place is one report of the final content", func(root string) {
			os.WriteFile(filepath.Join(root, "a.md"), []byte(strings.Repeat("long ", 40)), 0o644)
			time.Sleep(200 * time.Millisecond)
			f, _ := os.OpenFile(filepath.Join(root, "a.md"), os.O_WRONLY|os.O_TRUNC, 0o644)
			time.Sleep(150 * time.Millisecond)
			f.WriteString("par")
			time.Sleep(150 * time.Millisecond)
			f.WriteString("tial then " + strings.Repeat("whole ", 40))
			f.Close()
		}, []string{"changed a.md " + strings.Repeat("long ", 40), "changed a.md partial then " + strings.Repeat("whole ", 40)}},
		{"a file cut to under half is reported, a little later", func(root string) {
			os.WriteFile(filepath.Join(root, "a.md"), []byte(strings.Repeat("long ", 40)), 0o644)
			time.Sleep(200 * time.Millisecond)
			os.WriteFile(filepath.Join(root, "a.md"), []byte("short"), 0o644)
		}, []string{"changed a.md " + strings.Repeat("long ", 40), "changed a.md short"}},
		{"file left empty is reported in the end", func(root string) {
			os.WriteFile(filepath.Join(root, "a.md"), nil, 0o644)
		}, []string{"changed a.md "}},
		{"new file in a subdirectory", func(root string) {
			os.WriteFile(filepath.Join(root, "sub", "b.md"), []byte("b"), 0o644)
		}, []string{"changed sub/b.md b"}},
		{"new directory with a file already in it", func(root string) {
			os.MkdirAll(filepath.Join(root, "x", "y"), 0o755)
			os.WriteFile(filepath.Join(root, "x", "y", "c.md"), []byte("c"), 0o644)
		}, []string{"changed x/y/c.md c"}},
		{"remove", func(root string) {
			os.Remove(filepath.Join(root, "a.md"))
		}, []string{"removed a.md"}},
		{"other files and skipped directories are ignored", func(root string) {
			os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644)
			os.WriteFile(filepath.Join(root, ".hidden", "h.md"), []byte("x"), 0o644)
		}, nil},
		{"directory moved away", func(root string) {
			os.Rename(filepath.Join(root, "sub"), filepath.Join(filepath.Dir(root), filepath.Base(root)+"-moved"))
		}, []string{"dir-removed sub"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, rec := start(t)
			c.act(root)
			assert.Eventually(t, func() bool { return len(rec.events()) >= len(c.want) }, 2*time.Second, 10*time.Millisecond)
			time.Sleep(500 * time.Millisecond)
			assert.Equal(t, c.want, rec.events())
		})
	}
}
