package hub

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wkalt/mdwizard/internal/store"
)

const threadDoc = "# Plan\n\nThe launch is planned for the\nthird quarter of next year.\n\nBudget is two million.\n"

func TestThreadView(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": threadDoc})
	b := e.browser("t1", "a.md")
	id := b.comment("third quarter", "Which month?")
	v := e.thread(id)
	assert.Equal(t, "a.md", v.File)
	assert.Equal(t, "third quarter", v.Quote)
	assert.Equal(t, "third quarter", v.Text)
	assert.Equal(t, []int{4, 4}, []int{v.StartLine, v.EndLine})
	assert.True(t, v.AwaitingAgent)
	assert.Equal(t, store.StatusOpen, v.Status)
	require.Len(t, v.Messages, 1)
	assert.Equal(t, "Which month?", v.Messages[0].Body)
	assert.Equal(t, AuthorUser, v.Messages[0].Author)

	spanning := b.comment("planned for the third", "x")
	v = e.thread(spanning)
	assert.Equal(t, []int{3, 4}, []int{v.StartLine, v.EndLine})
}

func TestAnchorFollowsEdits(t *testing.T) {
	cases := []struct {
		name     string
		agent    bool
		old, new string
		text     string
		lines    []int
	}{
		{"insertion before, by the user", false, "The launch", "As agreed, the launch", "third quarter", nil},
		{"insertion before, by the agent", true, "# Plan\n", "# Plan\n\nA new intro paragraph.\n", "third quarter", []int{6, 6}},
		{"deletion before", true, "# Plan\n\n", "", "third quarter", []int{2, 2}},
		{"insertion after", false, "next year", "next fiscal year", "third quarter", nil},
		{"insertion inside", false, "third quarter", "third calendar quarter", "third calendar quarter", nil},
		{"deletion inside", true, "third quarter", "third", "third", []int{4, 4}},
		{"start deleted", true, "the\nthird quarter", "the\nquarter", "quarter", []int{4, 4}},
		{"rewrap of the paragraph", true, "planned for the\nthird quarter of", "planned\nfor the third\nquarter of", "third quarter", []int{4, 5}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, map[string]string{"a.md": threadDoc})
			b := e.browser("t1", "a.md")
			id := b.comment("third quarter", "Which month?")
			if c.agent {
				e.agent("a.md", strings.Replace(threadDoc, c.old, c.new, 1))
			} else {
				b.replace(strings.ReplaceAll(c.old, "\n", " "), c.new)
			}
			v := e.thread(id)
			assert.False(t, v.Outdated)
			assert.Equal(t, c.text, v.Text)
			assert.Equal(t, "third quarter", v.Quote, "the original quote is kept")
			if c.lines != nil {
				assert.Equal(t, c.lines, []int{v.StartLine, v.EndLine})
			}
			disk := strings.Split(e.read("a.md"), "\n")
			got := strings.Join(disk[v.StartLine-1:v.EndLine], " ")
			for _, word := range strings.Fields(c.text) {
				assert.Contains(t, got, word, "reported lines hold the text")
			}
		})
	}
}

func TestAnchorOutdatedAndFallbacks(t *testing.T) {
	long := "# Plan\n\nWe will ship the new billing system to all customers in the third quarter.\n\nBudget is two million.\n"
	cases := []struct {
		name     string
		doc      string
		quote    string
		rewrite  [2]string
		outdated bool
		text     string
	}{
		{"anchored text deleted", threadDoc, "third quarter", [2]string{"for the\nthird quarter of next year", "next year"}, true, ""},
		{"whole paragraph deleted", threadDoc, "third quarter", [2]string{"The launch is planned for the\nthird quarter of next year.\n\n", ""}, true, ""},
		{
			"paragraph retyped with small changes is found again", long,
			"ship the new billing system to all customers",
			[2]string{"We will ship the new billing system to all customers in", "We plan to ship a new billing system to most customers during"},
			false, "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, map[string]string{"a.md": c.doc})
			b := e.browser("t1", "a.md")
			id := b.comment(c.quote, "?")
			e.agent("a.md", strings.Replace(c.doc, c.rewrite[0], c.rewrite[1], 1))
			v := e.thread(id)
			assert.Equal(t, c.outdated, v.Outdated)
			assert.Equal(t, c.quote, v.Quote)
			if c.outdated {
				assert.Empty(t, v.Text)
				assert.Zero(t, v.StartLine)
				require.NoError(t, e.hub.Reply(id, AuthorAgent, "still works"))
				require.NoError(t, e.hub.Resolve(id, AuthorAgent, ""))
				assert.Equal(t, store.StatusResolved, e.thread(id).Status)
				return
			}
			assert.NotEmpty(t, v.Text)
			assert.NotZero(t, v.StartLine)
		})
	}
}

func TestQuoteFoundAgainAfterWholeFileReplace(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": threadDoc})
	b := e.browser("t1", "a.md")
	id := b.comment("Budget is two million", "Sure?")
	// Every unit is deleted and retyped: the anchor has nothing left, but
	// the quote is still in the text.
	next := "Completely different opening.\n\nSomething else entirely here.\n\nAnd then: Budget is two million.\n"
	e.agent("a.md", next)
	v := e.thread(id)
	assert.False(t, v.Outdated)
	assert.Equal(t, "Budget is two million", v.Text)
	assert.Equal(t, []int{5, 5}, []int{v.StartLine, v.EndLine})
}

func TestThreadLifecycle(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": threadDoc})
	b := e.browser("t1", "a.md")
	id := b.comment("two million", "Is that right?")

	require.NoError(t, e.hub.Reply(id, AuthorAgent, "In which currency?"))
	v := e.thread(id)
	assert.False(t, v.AwaitingAgent, "the agent spoke last")
	assert.Equal(t, store.StatusOpen, v.Status)

	require.NoError(t, e.hub.Reply(id, AuthorUser, "Dollars."))
	assert.True(t, e.thread(id).AwaitingAgent)

	e.agent("a.md", strings.Replace(threadDoc, "two million", "two million dollars", 1))
	require.NoError(t, e.hub.Resolve(id, AuthorAgent, "Added the currency."))
	v = e.thread(id)
	assert.Equal(t, store.StatusResolved, v.Status)
	assert.False(t, v.AwaitingAgent)
	require.NotNil(t, v.ResolvedVersion)
	require.Len(t, v.Messages, 4)

	segs, err := e.hub.Diff(v.CreatedVersion, *v.ResolvedVersion)
	require.NoError(t, err)
	var added []string
	for _, s := range segs {
		if s.Op == "+" {
			added = append(added, s.Text)
		}
	}
	assert.Equal(t, []string{" dollars"}, added, "the resolved thread shows what changed")

	require.NoError(t, e.hub.Reopen(id, AuthorUser, "Make it euros."))
	v = e.thread(id)
	assert.Equal(t, store.StatusOpen, v.Status)
	assert.True(t, v.AwaitingAgent)
	assert.Nil(t, v.ResolvedVersion)

	assert.ErrorIs(t, e.hub.Reply(999, AuthorAgent, "x"), ErrNoThread)
	assert.Error(t, e.hub.Reply(id, AuthorAgent, "  "))
}

func TestResolveSeesAnEditTheWatcherHasNotReported(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": threadDoc})
	b := e.browser("t1", "a.md")
	id := b.comment("two million", "?")
	e.put("a.md", strings.Replace(threadDoc, "two", "three", 1)) // no FileChanged
	require.NoError(t, e.hub.Resolve(id, AuthorAgent, "done"))
	v := e.thread(id)
	assert.Contains(t, e.content(*v.ResolvedVersion), "three million")
}

func TestWait(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": threadDoc, "b.md": "Other file text.\n"})
	ctx := context.Background()

	got, err := e.hub.Wait(ctx, 20*time.Millisecond)
	require.NoError(t, err)
	assert.Nil(t, got, "times out with nothing waiting")

	b := e.browser("t1", "a.md")
	result := make(chan []ThreadView, 1)
	go func() {
		views, _ := e.hub.Wait(ctx, 5*time.Second)
		result <- views
	}()
	time.Sleep(20 * time.Millisecond)
	id := b.comment("two million", "Check this")
	select {
	case views := <-result:
		require.Len(t, views, 1)
		assert.Equal(t, id, views[0].ID)
		assert.Equal(t, 6, views[0].StartLine)
	case <-time.After(2 * time.Second):
		t.Fatal("wait did not wake")
	}

	got, err = e.hub.Wait(ctx, time.Second)
	require.NoError(t, err)
	assert.Len(t, got, 1, "returns at once while a thread is waiting")

	require.NoError(t, e.hub.Reply(id, AuthorAgent, "Checking"))
	got, _ = e.hub.Wait(ctx, 20*time.Millisecond)
	assert.Nil(t, got, "not returned again after the agent replied")

	require.NoError(t, e.hub.Reply(id, AuthorUser, "And?"))
	got, _ = e.hub.Wait(ctx, time.Second)
	assert.Len(t, got, 1, "returned again once the user answers")

	require.NoError(t, e.hub.Resolve(id, AuthorAgent, ""))
	got, _ = e.hub.Wait(ctx, 20*time.Millisecond)
	assert.Nil(t, got, "resolved threads are not waiting")

	require.NoError(t, e.hub.Reopen(id, AuthorUser, "Not fixed"))
	other := e.browser("t2", "b.md").comment("Other file", "And this")
	got, _ = e.hub.Wait(ctx, time.Second)
	require.Len(t, got, 2, "threads from every file")
	assert.ElementsMatch(t, []int64{id, other}, []int64{got[0].ID, got[1].ID})

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.NoError(t, e.hub.Resolve(id, AuthorAgent, ""))
	require.NoError(t, e.hub.Resolve(other, AuthorAgent, ""))
	_, err = e.hub.Wait(cancelled, 0)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestThreadFilters(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": threadDoc, "b.md": "Other file text.\n"})
	a := e.browser("t1", "a.md")
	open := a.comment("two million", "one")
	done := a.comment("third quarter", "two")
	other := e.browser("t2", "b.md").comment("Other", "three")
	require.NoError(t, e.hub.Resolve(done, AuthorAgent, "ok"))
	require.NoError(t, e.hub.Reply(other, AuthorAgent, "why?"))

	cases := []struct {
		name   string
		filter Filter
		want   []int64
	}{
		{"open threads everywhere", Filter{}, []int64{open, other}},
		{"all threads", Filter{All: true}, []int64{open, done, other}},
		{"one file", Filter{Path: "a.md"}, []int64{open}},
		{"one file, all", Filter{Path: "a.md", All: true}, []int64{open, done}},
		{"awaiting the agent", Filter{Awaiting: true}, []int64{open}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			views, err := e.hub.Threads(c.filter)
			require.NoError(t, err)
			var ids []int64
			for _, v := range views {
				ids = append(ids, v.ID)
			}
			assert.ElementsMatch(t, c.want, ids)
		})
	}
	tree, err := e.hub.Tree()
	require.NoError(t, err)
	assert.Equal(t, []File{{"a.md", 1}, {"b.md", 1}}, tree)
}

func TestThreadFollowsTextThatReplacedIt(t *testing.T) {
	cases := []struct {
		name     string
		old, new string
		want     string
	}{
		{"words replaced by other words", "third quarter", "month of September", "month of September"},
		{"a rewrite that starts a word early", "the\nthird quarter of", "September of", "September"},
		{"replaced along with its surroundings", "third quarter of next year", "spring", "spring"},
		{"one word of it replaced", "quarter", "trimester", "third trimester"},
		{"its first word replaced", "third", "fourth", "fourth quarter"},
		{"its first word replaced by several", "third", "last full calendar", "last full calendar quarter"},
		{"its last word replaced by several", "quarter", "three month stretch", "third three month stretch"},
		{"its first two words rewritten", "third quarter of", "final months of", "final months"},
		{"words before it changed too, but not next to it", "for the\nthird", "in early Q4, the last", "last quarter"},
		{"its end deleted, words after it changed", "quarter of next year", "of this very year", "third"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, map[string]string{"a.md": threadDoc})
			b := e.browser("t1", "a.md")
			id := b.comment("third quarter", "Which month?")
			e.agent("a.md", strings.Replace(threadDoc, c.old, c.new, 1))
			v := e.thread(id)
			assert.False(t, v.Outdated)
			assert.Equal(t, c.want, v.Text)
			assert.Equal(t, "third quarter", v.Quote)
			assert.Contains(t, strings.Split(e.read("a.md"), "\n")[v.StartLine-1], strings.Fields(c.want)[0])
		})
	}
}

// TestThreadFollowsARewrittenSentence is a rewrite seen in use: the first
// words of the commented sentence were replaced and the last ones kept.
func TestThreadFollowsARewrittenSentence(t *testing.T) {
	old := "- **Incrementally adoptable.** Step 1 is a table of references to files where they already are. Each later\n  step (metadata, a search index, importing topics for analytics) is small and useful on its own.\n"
	next := "- **Adopt it one step at a time.** Start with a table that points at your files where they already live.\n  Add metadata, a search index or imported topics for analytics later; each step is small and pays off on\n  its own.\n"
	e := newEnv(t, map[string]string{"a.md": "# Principles\n\n" + old})
	b := e.browser("t1", "a.md")
	id := b.comment("Incrementally adoptable.** Step 1 is a table of references to files where they already are. Each later step (metadata, a search index, importing topics for analytics) is small and useful on its own.", "more natural")
	e.agent("a.md", "# Principles\n\n"+next)
	v := e.thread(id)
	assert.False(t, v.Outdated)
	assert.True(t, strings.HasPrefix(v.Text, "Adopt it one step at a time."), v.Text)
	assert.True(t, strings.HasSuffix(v.Text, "pays off on its own."), v.Text)
}
