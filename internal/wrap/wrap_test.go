package wrap

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func corpus(t *testing.T) map[string]string {
	paths, err := filepath.Glob("../../testdata/corpus/*.md")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	out := map[string]string{}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		require.NoError(t, err)
		out[filepath.Base(p)] = string(raw)
	}
	return out
}

func TestCorpusRoundTrip(t *testing.T) {
	for name, disk := range corpus(t) {
		t.Run(name, func(t *testing.T) {
			p := FromDisk(disk)
			assert.Equal(t, disk, p.Disk(), "projection must hold the exact bytes")
			logical := p.Logical()
			assert.NotContains(t, logical, "\r")
			assert.Equal(t, logical, FromDisk(logical).Logical(), "logical text has no soft breaks left")
			for _, width := range []int{0, 40, 80} {
				assert.Equal(t, disk, p.Update(logical, width).Disk(), "width %d", width)
			}
		})
	}
}

func TestUnwrap(t *testing.T) {
	cases := []struct {
		name string
		disk string
		want string
	}{
		{"paragraph", "one\ntwo\nthree\n", "one two three\n"},
		{"two paragraphs", "a\nb\n\nc\nd\n", "a b\n\nc d\n"},
		{"backslash hard break stays", "one\\\ntwo\n", "one\\\ntwo\n"},
		{"two-space hard break stays", "one  \ntwo\n", "one  \ntwo\n"},
		{"one trailing space is dropped", "one \ntwo\n", "one two\n"},
		{"list continuation", "- one\n  two\n- three\n", "- one two\n- three\n"},
		{"nested list continuation", "- a\n  - b\n    c\n", "- a\n  - b c\n"},
		{"quote with markers", "> one\n> two\n", "> one two\n"},
		{"quote with lazy line", "> one\ntwo\n", "> one two\n"},
		{"nested quote", "> > one\n> > two\n", "> > one two\n"},
		{"list in quote", "> - one\n>   two\n", "> - one two\n"},
		{"ordered item", "1. one\n   two\n", "1. one two\n"},
		{"fenced code is left", "```\na\nb\n```\n", "```\na\nb\n```\n"},
		{"indented code is left", "    a\n    b\n", "    a\n    b\n"},
		{"table is left", "| a |\n|---|\n| b |\n", "| a |\n|---|\n| b |\n"},
		{"html block is left", "<div>\na\nb\n</div>\n", "<div>\na\nb\n</div>\n"},
		{"setext heading is left", "a\nb\n===\n", "a\nb\n===\n"},
		{"front matter is left", "---\na: b\n\nc: d\ne: f\n---\n\nx\ny\n", "---\na: b\n\nc: d\ne: f\n---\n\nx y\n"},
		{"unterminated front matter is not front matter", "---\na\nb\n", "---\na b\n"},
		{"crlf", "one\r\ntwo\r\n\r\nx\r\n", "one two\n\nx\n"},
		{"no trailing newline", "one\ntwo", "one two"},
		{"link reference definition is left", "[a]: http://x\n  \"t\"\n", "[a]: http://x\n  \"t\"\n"},
		{"emphasis across the break", "*one\ntwo*\n", "*one two*\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := FromDisk(c.disk)
			assert.Equal(t, c.want, p.Logical())
			assert.Equal(t, c.disk, p.Disk())
		})
	}
}

func TestUpdate(t *testing.T) {
	cases := []struct {
		name    string
		disk    string
		logical string
		width   int
		want    string
	}{
		{
			"changed paragraph is wrapped, the other keeps its bytes",
			"aaa bbb\nccc\n\nxx\nyy\n", "aaa bbb ccc ddd eee\n\nxx yy\n", 10,
			"aaa bbb\nccc ddd\neee\n\nxx\nyy\n",
		},
		{
			"width zero writes changed lines unwrapped",
			"aaa\nbbb\n", "aaa bbb ccc ddd eee fff\n", 0,
			"aaa bbb ccc ddd eee fff\n",
		},
		{
			"badly wrapped but unchanged paragraph is left alone",
			"a\nb\nc d e f g h i j k l m n o p\n\nnew\n", "a b c d e f g h i j k l m n o p\n\nnewer text\n", 10,
			"a\nb\nc d e f g h i j k l m n o p\n\nnewer text\n",
		},
		{
			"list item continuation is indented",
			"- x\n", "- one two three four five\n", 12,
			"- one two\n  three four\n  five\n",
		},
		{
			"ordered item continuation aligns under the text",
			"1. x\n", "10. one two three four\n", 12,
			"10. one two\n    three\n    four\n",
		},
		{
			"quote marker is repeated",
			"> x\n", "> one two three four five\n", 12,
			"> one two\n> three four\n> five\n",
		},
		{
			"list in quote",
			"> - x\n", "> - one two three four\n", 12,
			"> - one two\n>   three\n>   four\n",
		},
		{
			"heading is never wrapped",
			"# x\n", "# one two three four five six\n", 10,
			"# one two three four five six\n",
		},
		{
			"table is never wrapped",
			"| a |\n|---|\n", "| one two three four five |\n|---|\n", 10,
			"| one two three four five |\n|---|\n",
		},
		{
			"code is never wrapped",
			"```\nx\n```\n", "```\none two three four five\n```\n", 10,
			"```\none two three four five\n```\n",
		},
		{
			"link destination and title are not broken",
			"x\n", "see [a b](http://x \"t u v w x y z\") end\n", 10,
			"see [a\nb](http://x \"t u v w x y z\")\nend\n",
		},
		{
			"new lines take the file's line ending",
			"a\r\n\r\nb\r\n", "a\n\nb\n\none two three\n", 8,
			"a\r\n\r\nb\r\n\r\none two\r\nthree\r\n",
		},
		{
			"trailing spaces survive",
			"x\n", "one two three \n", 8,
			"one two\nthree \n",
		},
		{
			"a word longer than the width stays whole",
			"x\n", "a bbbbbbbbbbbbbbbbbbbb c\n", 6,
			"a\nbbbbbbbbbbbbbbbbbbbb\nc\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FromDisk(c.disk).Update(c.logical, c.width)
			assert.Equal(t, c.want, got.Disk())
			assert.Equal(t, c.logical, got.Logical())
			assert.Equal(t, c.logical, FromDisk(got.Disk()).Logical())
		})
	}
}

/*
TestWrapNeverChangesMeaning builds paragraphs out of words that would start a
new block if a line began with them, wraps at every width, and requires that
unwrapping gives the text back. Any break that turned a word into a list
marker or a heading would fail to unwrap.
*/
func TestWrapNeverChangesMeaning(t *testing.T) {
	words := []string{
		"word", "-", "+", "*", "1.", "2)", "#", "##", ">", "```", "~~~", "===", "---",
		"|", "a|b", "<div>", "***", "___", "10.", "text", "longerword", "[x]:", "\\",
		"`code span`", "*em text*", "[link text](http://x)", ":--", "1986.",
	}
	prefixes := []string{"", "- ", "> ", "1. ", "> - ", "  - "}
	rng := rand.New(rand.NewSource(3))
	for n := 0; n < 4000; n++ {
		var parts []string
		for i := 3 + rng.Intn(14); i > 0; i-- {
			parts = append(parts, words[rng.Intn(len(words))])
		}
		logical := "intro\n\n" + prefixes[rng.Intn(len(prefixes))] + "start " + strings.Join(parts, " ") + "\n"
		if FromDisk(logical).Logical() != logical {
			continue
		}
		width := 4 + rng.Intn(30)
		// wrapFresh is called directly: Update would hide a bad break by
		// falling back to the unwrapped line.
		got := FromDisk("intro\n").align(logical, "\n").wrapFresh(logical, width, "\n")
		require.Equal(t, logical, FromDisk(got.Disk()).Logical(), "width %d disk %q", width, got.Disk())
	}
}

func TestInferWidth(t *testing.T) {
	long := strings.Repeat("word ", 30) + "\n"
	cases := []struct {
		name  string
		disk  string
		width int
		ok    bool
	}{
		{"empty file gives no evidence", "", 0, false},
		{"only short paragraphs give no evidence", "# T\n\nshort\n\nalso short\n", 0, false},
		{"long single lines mean unwrapped", long + "\n" + long, 0, true},
		{"wrapped near 80 snaps to 80", strings.Repeat("x", 76) + "\n" + strings.Repeat("y", 78) + "\nend\n", 80, true},
		{"wrapped near 70 snaps to 72", strings.Repeat("x", 70) + "\nend\n", 72, true},
		{"mostly unwrapped with one wrapped paragraph", long + "\n" + long + "\n" + "a\nb\n", 0, true},
		{"hard breaks are not wrapping", "one\\\ntwo\\\nthree\n", 0, false},
		{"list items count", "- " + strings.Repeat("x", 76) + "\n  more\n", 80, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			width, ok := InferWidth(c.disk)
			assert.Equal(t, c.width, width)
			assert.Equal(t, c.ok, ok)
		})
	}
	width, ok := InferWidth(corpus(t)["wrapped.md"])
	assert.Equal(t, 80, width)
	assert.True(t, ok)
	width, ok = InferWidth(corpus(t)["unwrapped.md"])
	assert.Zero(t, width)
	assert.True(t, ok)
}

func TestDiskLines(t *testing.T) {
	disk := "# T\n\none two\nthree four\nfive\n\n- a\n  b\n"
	p := FromDisk(disk)
	logical := p.Logical()
	require.Equal(t, "# T\n\none two three four five\n\n- a b\n", logical)
	cases := []struct {
		name        string
		quote       string
		first, last int
	}{
		{"heading", "T", 1, 1},
		{"first line of paragraph", "one", 3, 3},
		{"word after first break", "three", 4, 4},
		{"spanning two breaks", "two three four five", 3, 5},
		{"last line of paragraph", "five", 5, 5},
		{"list item continuation", "b", 8, 8},
		{"whole list item", "a b", 7, 8},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start := strings.Index(logical, c.quote)
			require.GreaterOrEqual(t, start, 0)
			first, last := p.DiskLines(start, start+len(c.quote))
			assert.Equal(t, []int{c.first, c.last}, []int{first, last})
		})
	}
}

func TestDiskLinesAfterWrap(t *testing.T) {
	p := FromDisk("x\n").Update("one two three four five six\n", 10)
	require.Equal(t, "one two\nthree four\nfive six\n", p.Disk())
	first, last := p.DiskLines(8, 13)
	assert.Equal(t, []int{2, 2}, []int{first, last})
	first, last = p.DiskLines(0, 27)
	assert.Equal(t, []int{1, 3}, []int{first, last})
}
