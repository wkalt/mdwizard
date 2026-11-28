package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const wrappedDoc = "# Title\n\nThe quick brown fox jumps\nover the lazy dog and keeps\non running.\n\nSecond paragraph here.\n"

func TestLoadingChangesNoFile(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": wrappedDoc, "b.md": "one\r\ntwo\r\n", "c.md": "no newline"})
	before, err := os.Stat(filepath.Join(e.root, "a.md"))
	require.NoError(t, err)
	for _, name := range []string{"a.md", "b.md", "c.md"} {
		e.browser("t1", name)
	}
	e.flush()
	assert.Equal(t, wrappedDoc, e.read("a.md"))
	assert.Equal(t, "one\r\ntwo\r\n", e.read("b.md"))
	assert.Equal(t, "no newline", e.read("c.md"))
	after, err := os.Stat(filepath.Join(e.root, "a.md"))
	require.NoError(t, err)
	assert.Equal(t, before.ModTime(), after.ModTime(), "file must not be rewritten")
	assert.Equal(t, "# Title\n\nThe quick brown fox jumps over the lazy dog and keeps on running.\n\nSecond paragraph here.\n", e.text("a.md"))
}

func TestBrowserEditReachesFile(t *testing.T) {
	cases := []struct {
		name     string
		old, new string
		want     string
	}{
		{
			"edited paragraph is rewrapped at the inferred width, the rest untouched",
			"lazy dog", "extremely lazy and rather large dog",
			"# Title\n\nThe quick brown fox jumps over the lazy dog and keeps on running.\n\nSecond paragraph here.\n",
		},
		{
			"edit outside the wrapped paragraph leaves its line breaks",
			"Second", "Another",
			"# Title\n\nThe quick brown fox jumps\nover the lazy dog and keeps\non running.\n\nAnother paragraph here.\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, map[string]string{"a.md": wrappedDoc})
			b := e.browser("t1", "a.md")
			b.replace(c.old, c.new)
			e.flush()
			got := e.read("a.md")
			if c.old == "Second" {
				assert.Equal(t, c.want, got)
				return
			}
			assert.Contains(t, got, "extremely lazy and rather large dog")
			assert.True(t, strings.HasSuffix(got, "\n\nSecond paragraph here.\n"))
			for _, line := range strings.Split(got, "\n") {
				assert.LessOrEqual(t, len(line), 72, "line %q", line)
			}
		})
	}
}

func TestWrapOverride(t *testing.T) {
	off, narrow := 0, 20
	cases := []struct {
		name string
		wrap *int
		want string
	}{
		{"off leaves an edited paragraph on one line", &off, "# Title\n\nThe quick red fox jumps over the lazy dog and keeps on running.\n\nSecond paragraph here.\n"},
		{"a width overrides the inferred one", &narrow, "# Title\n\nThe quick red fox\njumps over the lazy\ndog and keeps on\nrunning.\n\nSecond paragraph here.\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := &env{t: t, root: t.TempDir(), now: time.Unix(1_700_000_000, 0), wrap: c.wrap}
			e.put("a.md", wrappedDoc)
			e.start()
			t.Cleanup(func() { e.db.Close() })
			b := e.browser("t1", "a.md")
			b.replace("brown", "red")
			e.flush()
			assert.Equal(t, c.want, e.read("a.md"))
		})
	}
}

func TestAgentRewrapIsNotAChange(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": wrappedDoc})
	b := e.browser("t1", "a.md")
	before := len(e.versions("a.md"))
	rewrapped := "# Title\n\nThe quick brown fox jumps over the lazy dog\nand keeps on running.\n\nSecond paragraph here.\n"
	e.agent("a.md", rewrapped)
	b.pump()
	assert.Empty(t, b.sub.C, "no ops are sent")
	assert.Len(t, e.versions("a.md"), before, "no version is recorded")
	e.flush()
	assert.Equal(t, rewrapped, e.read("a.md"), "the agent's line breaks are kept")

	b.replace("Second", "Another")
	e.flush()
	assert.Equal(t, strings.Replace(rewrapped, "Second", "Another", 1), e.read("a.md"))
}

func TestAgentEditReachesBrowser(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": wrappedDoc})
	b := e.browser("t1", "a.md")
	e.agent("a.md", strings.Replace(wrappedDoc, "lazy dog", "sleepy cat", 1))
	b.pump()
	assert.Contains(t, b.doc.Text(), "over the sleepy cat and keeps")
	assert.Equal(t, e.text("a.md"), b.doc.Text())
}

func TestConcurrentEditsToOneParagraphBothSurvive(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": wrappedDoc})
	b := e.browser("t1", "a.md")
	ops := b.edit("quick", "speedy")
	e.agent("a.md", strings.Replace(wrappedDoc, "lazy", "sleepy", 1))
	b.send(ops)
	b.pump()
	e.flush()
	want := "The speedy brown fox jumps over the sleepy dog and keeps on running."
	assert.Contains(t, e.text("a.md"), want)
	assert.Equal(t, e.text("a.md"), b.doc.Text())
	assert.Contains(t, strings.ReplaceAll(e.read("a.md"), "\n", " "), want)
}

func TestFileAlwaysMatchesText(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": wrappedDoc})
	b := e.browser("t1", "a.md")
	b.replace("quick", "very quick")
	e.agent("a.md", strings.Replace(e.read("a.md"), "Second", "Third", 1))
	b.pump()
	b.replace("running", "walking")
	e.flush()
	p := e.read("a.md")
	assert.Contains(t, p, "Third paragraph")
	assert.Contains(t, strings.ReplaceAll(p, "\n", " "), "very quick")
	assert.Contains(t, strings.ReplaceAll(p, "\n", " "), "walking")
	b.pump()
	assert.Equal(t, e.text("a.md"), b.doc.Text())
}

func TestNewlineTypedIntoParagraphIsNormalised(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "one two three\n"})
	b := e.browser("t1", "a.md")
	b.replace("two ", "two\n")
	e.flush()
	b.pump()
	assert.Equal(t, "one two three\n", e.text("a.md"), "a soft break never stays in the shared text")
	assert.Equal(t, e.text("a.md"), b.doc.Text())
}

func TestUnseenAgentWriteIsNotOverwritten(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "alpha\n\nbeta\n"})
	b := e.browser("t1", "a.md")
	b.replace("alpha", "ALPHA")
	e.put("a.md", "alpha\n\nbeta gamma\n") // written, but the watcher has not fired
	e.flush()
	assert.Equal(t, "ALPHA\n\nbeta gamma\n", e.read("a.md"))
}

func TestPaths(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "x\n", "sub/b.md": "y\n", "notes.txt": "z"})
	outside := filepath.Join(t.TempDir(), "secret.md")
	require.NoError(t, os.WriteFile(outside, []byte("secret\n"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(e.root, "link.md")))
	require.NoError(t, os.Symlink(filepath.Dir(outside), filepath.Join(e.root, "linkdir")))
	require.NoError(t, os.MkdirAll(filepath.Join(e.root, ".hidden"), 0o755))
	e.put(".hidden/h.md", "h\n")

	cases := []struct {
		name string
		path string
		ok   bool
	}{
		{"file in root", "a.md", true},
		{"file in subdirectory", "sub/b.md", true},
		{"parent traversal", "../a.md", false},
		{"traversal inside", "sub/../../x.md", false},
		{"absolute path", outside, false},
		{"not markdown", "notes.txt", false},
		{"symlinked file", "link.md", false},
		{"through a symlinked directory", "linkdir/secret.md", false},
		{"hidden directory", ".hidden/h.md", false},
		{"the database directory", ".mdwizard/mdwizard.db", false},
		{"empty", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.hub.Text(c.path)
			if c.ok {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, ErrPath)
		})
	}
	tree, err := e.hub.Tree()
	require.NoError(t, err)
	assert.Equal(t, []File{{Path: "a.md"}, {Path: "sub/b.md"}}, tree)
}

func TestTreeFollowsDisk(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "x\n"})
	b := e.browser("t1", "a.md")
	e.agent("deep/er/new.md", "hello\n")
	tree, err := e.hub.Tree()
	require.NoError(t, err)
	assert.Equal(t, []File{{Path: "a.md"}, {Path: "deep/er/new.md"}}, tree)

	require.NoError(t, os.Remove(filepath.Join(e.root, "a.md")))
	require.NoError(t, e.hub.FileRemoved("a.md"))
	tree, err = e.hub.Tree()
	require.NoError(t, err)
	assert.Equal(t, []File{{Path: "deep/er/new.md"}}, tree)

	var types []string
	for len(b.sub.C) > 0 {
		types = append(types, (<-b.sub.C).Type)
	}
	assert.Equal(t, []string{EventTree, EventGone, EventTree}, types)
}
