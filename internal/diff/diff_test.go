package diff

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func applySlices(a, b []string, edits []Edit) []string {
	var out []string
	at := 0
	for _, e := range edits {
		out = append(out, a[at:e.A0]...)
		out = append(out, b[e.B0:e.B1]...)
		at = e.A1
	}
	return append(out, a[at:]...)
}

func lcsLen(a, b []string) int {
	prev := make([]int, len(b)+1)
	for i := range a {
		cur := make([]int, len(b)+1)
		for j := range b {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(cur[j], prev[j+1])
			}
		}
		prev = cur
	}
	return prev[len(b)]
}

func TestSlices(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want []Edit
	}{
		{"both empty", "", "", nil},
		{"equal", "abc", "abc", nil},
		{"insert into empty", "", "ab", []Edit{{0, 0, 0, 2}}},
		{"delete all", "ab", "", []Edit{{0, 2, 0, 0}}},
		{"replace middle", "abc", "axc", []Edit{{1, 2, 1, 2}}},
		{"insert at end", "ab", "abc", []Edit{{2, 2, 2, 3}}},
		{"two separate edits", "abcdef", "xbcdey", []Edit{{0, 1, 0, 1}, {5, 6, 5, 6}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, b := strings.Split(c.a, ""), strings.Split(c.b, "")
			if c.a == "" {
				a = nil
			}
			if c.b == "" {
				b = nil
			}
			assert.Equal(t, c.want, Slices(a, b))
		})
	}
}

func TestSlicesRandomIsMinimal(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 3000; n++ {
		a, b := randTokens(rng), randTokens(rng)
		edits := Slices(a, b)
		require.Equal(t, strings.Join(b, ""), strings.Join(applySlices(a, b, edits), ""))
		changed := 0
		for _, e := range edits {
			changed += (e.A1 - e.A0) + (e.B1 - e.B0)
		}
		require.Equal(t, len(a)+len(b)-2*lcsLen(a, b), changed, "a=%v b=%v", a, b)
	}
}

func randTokens(rng *rand.Rand) []string {
	out := make([]string, rng.Intn(24))
	for i := range out {
		out[i] = string(rune('a' + rng.Intn(3)))
	}
	return out
}

func TestTokens(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"empty", "", nil},
		{"words and spaces", "foo  bar", []string{"foo", "  ", "bar"}},
		{"punctuation is per rune", "a.,b", []string{"a", ".", ",", "b"}},
		{"newlines are per rune", "a\n\nb", []string{"a", "\n", "\n", "b"}},
		{"non-ascii letters", "héllo wörld", []string{"héllo", " ", "wörld"}},
		{"astral rune", "a😀b", []string{"a", "😀", "b"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, Tokens(c.in))
		})
	}
}

func TestText(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want []TextEdit
	}{
		{"no change", "one two\n", "one two\n", nil},
		{"replace a word", "one two three\n", "one 2 three\n", []TextEdit{{4, 3, "2"}}},
		{"insert a line", "a\nc\n", "a\nb\nc\n", []TextEdit{{2, 0, "b\n"}}},
		{"offsets count utf-16 units", "😀 old\n", "😀 new\n", []TextEdit{{3, 3, "new"}}},
		{"only the changed letters of a word", "the colour red\n", "the color red\n", []TextEdit{{8, 1, ""}}},
		{"a letter typed into a word", "hello\n", "hexllo\n", []TextEdit{{2, 0, "x"}}},
		{"words that merely share an ending are replaced whole", "third quarter\n", "third September\n", []TextEdit{{6, 7, "September"}}},
		{"astral runes are compared whole", "a😀b\n", "a😁b\n", []TextEdit{{1, 2, "😁"}}},
		{"edits on two lines", "aa bb\ncc dd\n", "aa xx\ncc yy\n", []TextEdit{{3, 2, "xx"}, {9, 2, "yy"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Text(c.a, c.b)
			assert.Equal(t, c.want, got)
			assert.Equal(t, c.b, Apply(c.a, got))
		})
	}
}

func TestTextRandomRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	words := []string{"alpha", "beta", "😀", " ", "\n", ".", "gamma", "  "}
	gen := func() string {
		var sb strings.Builder
		for i := rng.Intn(40); i > 0; i-- {
			sb.WriteString(words[rng.Intn(len(words))])
		}
		return sb.String()
	}
	for n := 0; n < 2000; n++ {
		a, b := gen(), gen()
		require.Equal(t, b, Apply(a, Text(a, b)))
	}
}

func TestMerge3(t *testing.T) {
	cases := []struct {
		name               string
		base, ours, theirs string
		want               string
	}{
		{"only theirs changed", "a b c\n", "a b c\n", "a X c\n", "a X c\n"},
		{"only ours changed", "a b c\n", "a Y c\n", "a b c\n", "a Y c\n"},
		{"different words of one line", "one two three\n", "ONE two three\n", "one two THREE\n", "ONE two THREE\n"},
		{"different lines", "a\nb\nc\n", "a\nb\nc2\n", "a1\nb\nc\n", "a1\nb\nc2\n"},
		{"same change on both sides", "a b\n", "a c\n", "a c\n", "a c\n"},
		{"same word rewritten keeps both", "a b c\n", "a ours c\n", "a theirs c\n", "a ourstheirs c\n"},
		{"theirs deletes around what ours rewrote", "a b c\n", "a ours c\n", "a c\n", "a oursc\n"},
		{"ours inserts inside what theirs deleted", "one two three four\n", "one two NEW three four\n", "one four\n", "one NEW four\n"},
		{"theirs rewrites a sentence ours added a word to", "The first version of it.\n", "The first and best version of it.\n", "The agent replaced it.\n", "The agentand best  replaced it.\n"},
		{"inserts at the same place keep both", "a\n", "a\nours\n", "a\ntheirs\n", "a\nours\ntheirs\n"},
		{"theirs is a stale whole-file rewrite", "t\n\nx y z\n\nend\n", "t\n\nx y z\n\nend more\n", "t\n\nx Q z\n\nend\n", "t\n\nx Q z\n\nend more\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, Merge3(c.base, c.ours, c.theirs))
		})
	}
}

func TestDepthLimitStillProducesValidScript(t *testing.T) {
	a := make([]string, 3*maxD)
	b := make([]string, 3*maxD)
	for i := range a {
		a[i], b[i] = "a", "b"
	}
	got := applySlices(a, b, Slices(a, b))
	assert.Equal(t, b, got)
}

func TestSegments(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want []Segment
	}{
		{"no change", "one two\n", "one two\n", []Segment{{Same, "one two\n"}}},
		{"whole words, not letters", "the colour red\n", "the color red\n", []Segment{{Same, "the "}, {Removed, "colour"}, {Added, "color"}, {Same, " red\n"}}},
		{"adjacent changed words are one change", "in the third quarter of\n", "in the month of September of\n", []Segment{{Same, "in the "}, {Removed, "third quarter"}, {Added, "month of September"}, {Same, " of\n"}}},
		{"insertion only", "a c\n", "a b c\n", []Segment{{Same, "a "}, {Added, "b "}, {Same, "c\n"}}},
		{"deletion only", "a b c\n", "a c\n", []Segment{{Same, "a "}, {Removed, "b "}, {Same, "c\n"}}},
		{"changes on separate lines stay separate", "a\nb\nc\n", "x\nb\ny\n", []Segment{{Removed, "a"}, {Added, "x"}, {Same, "\nb\n"}, {Removed, "c"}, {Added, "y"}, {Same, "\n"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Segments(c.a, c.b)
			assert.Equal(t, c.want, got)
			var before, after strings.Builder
			for _, s := range got {
				if s.Op != Added {
					before.WriteString(s.Text)
				}
				if s.Op != Removed {
					after.WriteString(s.Text)
				}
			}
			assert.Equal(t, c.a, before.String())
			assert.Equal(t, c.b, after.String())
		})
	}
}
