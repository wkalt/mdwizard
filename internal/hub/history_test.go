package hub

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wkalt/mdwizard/internal/crdt"
)

func authors(e *env, name string) []string {
	var out []string
	for _, v := range e.versions(name) {
		out = append(out, v.Author)
	}
	return out
}

func TestVersionCoalescing(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "one two three\n"})
	b := e.browser("t1", "a.md")
	assert.Equal(t, []string{AuthorAgent}, authors(e, "a.md"), "the file as found is the first version")

	for _, w := range []string{"1", "12", "123"} {
		b.replace("one", w)
		e.flush()
		b.replace(w, "one")
		e.flush()
		e.now = e.now.Add(time.Second)
	}
	b.replace("one", "ONE")
	e.flush()
	assert.Equal(t, []string{AuthorAgent, AuthorUser}, authors(e, "a.md"), "a burst of typing is one version")

	e.agent("a.md", "ONE two three four\n")
	b.pump()
	assert.Equal(t, []string{AuthorAgent, AuthorUser, AuthorAgent}, authors(e, "a.md"), "a change of author starts a version")

	b.replace("four", "4")
	e.flush()
	e.now = e.now.Add(time.Minute)
	b.replace("two", "2")
	e.flush()
	assert.Equal(t, []string{AuthorAgent, AuthorUser, AuthorAgent, AuthorUser, AuthorUser}, authors(e, "a.md"), "an idle gap starts a version")

	var contents []string
	for _, v := range e.versions("a.md") {
		contents = append(contents, e.content(v.ID))
	}
	assert.Equal(t, []string{
		"one two three\n", "ONE two three\n", "ONE two three four\n", "ONE two three 4\n", "ONE 2 three 4\n",
	}, contents, "every state between bursts is kept")
}

func TestUnwrittenUserEditGetsItsOwnVersionBeforeAgentWrite(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "alpha\n\nbeta\n"})
	b := e.browser("t1", "a.md")
	b.replace("alpha", "ALPHA")
	e.agent("a.md", "alpha\n\nbeta gamma\n")
	assert.Equal(t, []string{AuthorAgent, AuthorUser, AuthorAgent}, authors(e, "a.md")[:3])
	assert.Equal(t, "ALPHA\n\nbeta\n", e.content(e.versions("a.md")[1].ID))
	assert.Equal(t, "ALPHA\n\nbeta gamma\n", e.read("a.md"))
}

func TestDiffIgnoresWrapping(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "one two three four\n"})
	e.browser("t1", "a.md")
	e.agent("a.md", "one two\nthree four five\n")
	vs := e.versions("a.md")
	require.Len(t, vs, 2)
	segs, err := e.hub.Diff(vs[0].ID, vs[1].ID)
	require.NoError(t, err)
	var changed []string
	for _, s := range segs {
		if s.Op != "=" {
			changed = append(changed, s.Op+s.Text)
		}
	}
	assert.Equal(t, []string{"+ five"}, changed)

	same, err := e.hub.Diff(vs[1].ID, vs[1].ID)
	require.NoError(t, err)
	require.Len(t, same, 1)
	assert.Equal(t, "=", same[0].Op)
}

func TestRestore(t *testing.T) {
	original := "# T\n\nThe first version of\nthis text, wrapped\nnarrowly.\n"
	e := newEnv(t, map[string]string{"a.md": original})
	b := e.browser("t1", "a.md")
	first := e.versions("a.md")[0].ID
	b.replace("first", "second")
	e.flush()
	e.agent("a.md", "# T\n\nAgent rewrote everything.\n")
	b.pump()
	before := e.versions("a.md")

	require.NoError(t, e.hub.Restore(first))
	b.pump()
	assert.Equal(t, original, e.read("a.md"), "the exact bytes are back")
	assert.Equal(t, e.text("a.md"), b.doc.Text())

	after := e.versions("a.md")
	require.Len(t, after, len(before)+1, "the restore is a new version")
	for i, v := range before {
		assert.Equal(t, v.ID, after[i].ID)
		assert.Equal(t, e.content(v.ID), e.content(after[i].ID), "nothing earlier is touched")
	}
	assert.Equal(t, original, e.content(after[len(after)-1].ID))
	assert.Equal(t, AuthorUser, after[len(after)-1].Author)

	b.replace("narrowly", "tightly")
	e.flush()
	assert.Len(t, e.versions("a.md"), len(after)+1, "an edit after a restore does not overwrite it")
}

func TestEditsWhileStoppedBecomeAVersion(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "one\n", "b.md": "untouched\n"})
	b := e.browser("t1", "a.md")
	id := b.comment("one", "hm")
	e.restart()
	e.put("a.md", "one two\n")
	e.put("c.md", "brand new\n")
	e.restart()

	assert.Equal(t, []string{AuthorAgent, AuthorAgent}, authors(e, "a.md"))
	assert.Equal(t, "one two\n", e.content(e.versions("a.md")[1].ID))
	assert.Len(t, e.versions("b.md"), 1)
	assert.Len(t, e.versions("c.md"), 1)
	assert.Equal(t, "one", e.thread(id).Text, "the thread is still anchored")
}

func TestStateSurvivesAKill(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "The plan is simple.\n"})
	b := e.browser("t1", "a.md")
	id := b.comment("simple", "Is it?")
	require.NoError(t, e.hub.Reply(id, AuthorAgent, "Mostly."))
	b.replace("plan", "revised plan")
	e.flush()
	b.replace("simple", "quite simple") // stored, but the file is never written
	e.restart()

	assert.Equal(t, "The revised plan is quite simple.\n", e.read("a.md"), "the stored edit is written at startup")
	assert.Equal(t, e.read("a.md"), e.text("a.md"))
	v := e.thread(id)
	assert.Equal(t, "simple", v.Text)
	require.Len(t, v.Messages, 2)
	assert.Equal(t, "Mostly.", v.Messages[1].Body)
	assert.GreaterOrEqual(t, len(e.versions("a.md")), 2)
}

func TestBrowserResync(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "one two three\n"})
	b := e.browser("t1", "a.md")
	b.replace("one", "1")
	b.pump()
	offline := b.edit("three", "3")
	e.agent("a.md", "1 two three four\n")

	apply := func(ev Event) {
		for _, op := range ev.State {
			b.doc.Apply(op)
		}
		for _, batch := range ev.Batches {
			for _, op := range batch.Ops {
				b.doc.Apply(op)
			}
		}
	}

	t.Run("tail when the server still has the batches", func(t *testing.T) {
		ev, err := e.hub.Open(b.sub, "a.md", 1)
		require.NoError(t, err)
		assert.Equal(t, EventSync, ev.Type)
		assert.NotEmpty(t, ev.Batches)
		apply(ev)
	})
	b.send(offline)
	assert.Equal(t, "1 two 3 four\n", e.text("a.md"))
	assert.Equal(t, e.text("a.md"), b.doc.Text())

	t.Run("whole state across a restart that compacted the log", func(t *testing.T) {
		more := b.edit("two", "2")
		require.NoError(t, e.hub.Close())
		e.restart()
		b.sub = e.hub.Subscribe("t1")
		e.agent("a.md", "1 two 3 four five\n")
		ev, err := e.hub.Open(b.sub, "a.md", 2)
		require.NoError(t, err)
		assert.Equal(t, EventDoc, ev.Type)
		apply(ev)
		b.send(more)
		assert.Equal(t, "1 2 3 four five\n", e.text("a.md"))
		assert.Equal(t, e.text("a.md"), b.doc.Text())
	})
}

func TestManyEditsCompactAndReload(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": "start\n"})
	b := e.browser("t1", "a.md")
	for i := 0; i < compactAfter+50; i++ {
		op, _ := b.doc.Insert(0, "x")
		b.send([]crdt.Op{op})
	}
	e.flush()
	want := strings.Repeat("x", compactAfter+50) + "start\n"
	assert.Equal(t, want, e.read("a.md"))
	e.restart()
	assert.Equal(t, want, e.text("a.md"))
	assert.Equal(t, want, e.read("a.md"))
}
