package hub

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const staleDoc = "# Notes\n\nFirst paragraph of the notes.\n\nSecond paragraph of the notes.\n\nThird paragraph of the notes.\n"

/*
TestStaleAgentWrite is the case the base heuristic exists for: the agent's
file is derived from what was on disk before the user's latest edits.
*/
func TestStaleAgentWrite(t *testing.T) {
	cases := []struct {
		name  string
		user  [2]string
		agent [2]string
		want  []string
		gone  []string
	}{
		{
			"user edit in another paragraph survives a whole-file write",
			[2]string{"Third paragraph", "Third and final paragraph"},
			[2]string{"First paragraph", "Opening paragraph"},
			[]string{"Opening paragraph of", "Third and final paragraph"}, []string{"First paragraph"},
		},
		{
			"user edit in the same paragraph as the agent's survives",
			[2]string{"of the notes.\n\nSecond", "of the notes, revised.\n\nSecond"},
			[2]string{"First", "Opening"},
			[]string{"Opening paragraph of the notes, revised."}, nil,
		},
		{
			"user insertion of a new paragraph survives",
			[2]string{"Third paragraph of the notes.\n", "Third paragraph of the notes.\n\nA fourth one.\n"},
			[2]string{"Second paragraph", "Middle paragraph"},
			[]string{"Middle paragraph", "A fourth one."}, nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, map[string]string{"a.md": staleDoc})
			b := e.browser("t1", "a.md")
			readByAgent := e.read("a.md")
			b.replace(c.user[0], c.user[1])
			e.flush()
			e.agent("a.md", strings.Replace(readByAgent, c.agent[0], c.agent[1], 1))
			b.pump()
			text := e.text("a.md")
			for _, w := range c.want {
				assert.Contains(t, text, w)
			}
			for _, g := range c.gone {
				assert.NotContains(t, text, g)
			}
			assert.Equal(t, text, e.read("a.md"), "the merged text is written back")
			assert.Equal(t, text, b.doc.Text())
		})
	}
}

func TestStaleWriteBeforeUserEditWasWritten(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	b.replace("Third", "Last") // not flushed: the file still has the old text
	e.agent("a.md", strings.Replace(staleDoc, "First", "Opening", 1))
	b.pump()
	assert.Contains(t, e.text("a.md"), "Opening paragraph")
	assert.Contains(t, e.text("a.md"), "Last paragraph")
	assert.Equal(t, e.text("a.md"), e.read("a.md"))
}

func TestStaleWriteHistoryKeepsBothSides(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	b.replace("Third", "Last")
	e.flush()
	agentFile := strings.Replace(staleDoc, "First", "Opening", 1)
	e.agent("a.md", agentFile)

	var contents []string
	for _, v := range e.versions("a.md") {
		contents = append(contents, e.content(v.ID))
	}
	assert.Contains(t, contents, staleDoc, "the original")
	assert.Contains(t, contents, strings.Replace(staleDoc, "Third", "Last", 1), "the user's edit")
	assert.Contains(t, contents, agentFile, "the agent's file exactly as written")
	assert.Equal(t, e.read("a.md"), contents[len(contents)-1], "the merge")
}

func TestGenuineRewriteIsAppliedAsWritten(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	b.replace("Third", "Last")
	e.flush()
	rewrite := "# Notes, rewritten\n\nEverything here is new text.\n\nNone of the old paragraphs remain.\n"
	e.agent("a.md", rewrite)
	b.pump()
	assert.Equal(t, rewrite, e.text("a.md"))
	assert.Equal(t, rewrite, e.read("a.md"))
	assert.Equal(t, rewrite, b.doc.Text())
}

func TestEditOfCurrentTextIsNotMistakenForStale(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	b.replace("Third", "Last")
	e.flush()
	// The agent read the current file and removed the user's paragraph.
	e.agent("a.md", strings.Replace(e.read("a.md"), "\nLast paragraph of the notes.\n", "", 1))
	b.pump()
	assert.NotContains(t, e.text("a.md"), "Last paragraph")
}

/*
TestRewriteAfterUserAddedWords is the hard case for the heuristic. The user
added words; the agent then replaced the paragraph. The agent's text is
nearer to the older state only because that state is shorter. It is still a
rewrite, and must not be merged with what it replaced.
*/
func TestRewriteAfterUserAddedWords(t *testing.T) {
	original := "# Title\n\nThe first version of this text, wrapped narrowly.\n"
	e := newEnv(t, map[string]string{"a.md": original})
	b := e.browser("t1", "a.md")
	b.replace("first", "first and best")
	e.flush()
	rewrite := "# Title\n\nThe agent replaced everything.\n"
	e.agent("a.md", rewrite)
	b.pump()
	assert.Equal(t, rewrite, e.text("a.md"))
	assert.Equal(t, rewrite, e.read("a.md"))
	assert.Equal(t, []string{AuthorAgent, AuthorUser, AuthorAgent}, authors(e, "a.md"))
}

func TestStaleRewriteOfOneParagraphKeepsUserWords(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	read := e.read("a.md")
	b.replace("Second paragraph", "Second and longer paragraph")
	e.flush()
	e.agent("a.md", strings.Replace(read, "Second paragraph of the notes.", "Middle section, reworded.", 1))
	b.pump()
	text := e.text("a.md")
	assert.Contains(t, text, "reworded")
	assert.Contains(t, text, "and longer", "the user's words are still there")
	assert.NotContains(t, text, "Second paragraph of the notes", "what the agent deleted is gone")
	assert.Equal(t, text, e.read("a.md"))
}

/*
TestAgentUndoingItsOwnWriteIsNotStale: the agent adds a paragraph and later
removes it again. The file is then what it was before, which must not be
read as a write based on that earlier state.
*/
func TestAgentUndoingItsOwnWriteIsNotStale(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	e.agent("a.md", "Added by the agent.\n\n"+staleDoc)
	b.pump()
	b.replace("Third", "Thirdd")
	e.flush()
	b.replace("Thirdd", "Third")
	e.flush()
	e.agent("a.md", staleDoc)
	b.pump()
	assert.Equal(t, staleDoc, e.text("a.md"))
	assert.Equal(t, staleDoc, e.read("a.md"))
}

func TestStaleWriteAfterAnEarlierAgentWriteStillMerges(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	e.agent("a.md", strings.Replace(staleDoc, "First", "Opening", 1))
	b.pump()
	read := e.read("a.md")
	b.replace("Third", "Final")
	e.flush()
	e.agent("a.md", strings.Replace(read, "Second", "Middle", 1))
	b.pump()
	for _, want := range []string{"Opening paragraph", "Middle paragraph", "Final paragraph"} {
		assert.Contains(t, e.text("a.md"), want)
	}
	assert.Equal(t, e.text("a.md"), e.read("a.md"))
}

/*
TestAgentWritingTwiceFromItsOwnFile: the agent writes, the server merges in
what the user had typed and writes that back, and the agent, which has not
read the file again, writes a second time from its own first version.
*/
func TestAgentWritingTwiceFromItsOwnFile(t *testing.T) {
	e := newEnv(t, map[string]string{"a.md": staleDoc})
	b := e.browser("t1", "a.md")
	b.replace("Third", "Third and last") // typed, not yet on disk
	first := strings.Replace(staleDoc, "First", "Opening", 1)
	e.agent("a.md", first)
	b.pump()
	b.replace("Second", "Second, typed meanwhile,")
	e.agent("a.md", strings.Replace(first, "of the notes.\n\nSecond", "of my notes.\n\nSecond", 1))
	b.pump()
	text := e.text("a.md")
	for _, want := range []string{"Opening paragraph of my notes", "Second, typed meanwhile, paragraph", "Third and last paragraph"} {
		assert.Contains(t, text, want)
	}
	assert.Equal(t, text, e.read("a.md"))
	assert.Equal(t, text, b.doc.Text())
}
