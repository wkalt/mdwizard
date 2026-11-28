package diff

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

/*
Tokens splits text for word-granular diffing: a run of letters and digits is
one token, a run of spaces or tabs is one token, and everything else
(punctuation, newlines) is a token per rune. Concatenating the tokens gives
back the text.
*/
func Tokens(s string) []string {
	var out []string
	for len(s) > 0 {
		n := tokenLen(s)
		out = append(out, s[:n])
		s = s[n:]
	}
	return out
}

func class(r rune) int {
	switch {
	case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	case r == ' ' || r == '\t':
		return 2
	}
	return 0
}

func tokenLen(s string) int {
	r, n := utf8.DecodeRuneInString(s)
	c := class(r)
	if c == 0 {
		return n
	}
	for n < len(s) {
		r2, n2 := utf8.DecodeRuneInString(s[n:])
		if class(r2) != c {
			break
		}
		n += n2
	}
	return n
}

// Lines splits text into lines, each keeping its trailing newline.
func Lines(s string) []string {
	if s == "" {
		return nil
	}
	out := strings.SplitAfter(s, "\n")
	if out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Units is the length of s in UTF-16 code units, the unit of all text offsets.
func Units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}
