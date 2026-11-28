package hub

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/store"
)

func TestFind(t *testing.T) {
	quote := "ship the new billing system to all customers"
	th := store.Thread{Quote: quote, Prefix: "plan is that we will ", Suffix: " before the end of the"}
	cases := []struct {
		name string
		text string
		near string
		want string
	}{
		{"the quote, unchanged", "Intro.\n\nThe plan is that we will " + quote + " before the end of the year.\n", "", quote},
		{"the nearest of two copies", quote + ".\n\nfiller\n\nAgain: " + quote + " here.\n", "Again", quote},
		{"between its old surroundings", "The plan is that we will launch billing v2 before the end of the year.\n", "", "launch billing v2"},
		{"a reworded copy, by shared words", "We now plan to ship a new billing system to most customers soon.\n", "", "ship a new billing system to most customers"},
		{"nothing like it", "Entirely unrelated text about something else altogether.\n", "", ""},
		{"surroundings too far apart", "plan is that we will " + strings.Repeat("pad ", 200) + " before the end of the year\n", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			near := diff.Units(c.text[:max(0, strings.Index(c.text, c.near))])
			lo, hi := find(c.text, th, near)
			assert.Equal(t, c.want, diff.Slice(c.text, lo, hi))
		})
	}
}

func TestFindCountsInUTF16Units(t *testing.T) {
	text := "😀😀 the quoted words here"
	lo, hi := find(text, store.Thread{Quote: "quoted words"}, 0)
	assert.Equal(t, []int{9, 21}, []int{lo, hi})
	assert.Equal(t, "quoted words", diff.Slice(text, lo, hi))
}

func TestShortQuotesAreNotMatchedFuzzily(t *testing.T) {
	lo, hi := find("some other word entirely\n", store.Thread{Quote: "some word"}, 0)
	assert.Equal(t, []int{0, 0}, []int{lo, hi})
}

func TestTrim(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		lo, hi int
		want   string
	}{
		{"nothing to trim", "one two", 0, 3, "one"},
		{"space on both sides", "one two three", 3, 8, "two"},
		{"only space", "one   two", 3, 6, ""},
		{"newlines", "one\n\ntwo", 2, 6, "e\n\nt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lo, hi := trim(c.text, c.lo, c.hi)
			assert.Equal(t, c.want, diff.Slice(c.text, lo, hi))
		})
	}
}
