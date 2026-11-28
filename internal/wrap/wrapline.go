package wrap

import (
	"strings"
	"unicode/utf8"
)

type wrapper struct {
	width  int
	eol    string
	ranges []gap
	base   int
}

/*
wrap breaks one logical line at width. The paragraph's content is
line[start:stop]; what precedes it is the container prefix (list marker,
quote marker, indentation) and what follows is trailing space and the newline.
*/
func (w wrapper) wrap(line string, start, stop int) Line {
	prefix, content, tail := line[:start], line[start:stop], line[stop:]
	cont := continuation(prefix)
	out := Line{Logical: line, fresh: true}
	var sb strings.Builder
	sb.WriteString(prefix)
	from, last, used := 0, -1, utf8.RuneCountInString(prefix)
	for _, b := range append(w.candidates(content, start), len(content)) {
		if last >= from && used+utf8.RuneCountInString(content[from:b]) > w.width {
			sb.WriteString(content[from:last])
			sb.WriteString(w.eol)
			sb.WriteString(cont)
			out.Breaks = append(out.Breaks, start+last)
			from, used = last+1, utf8.RuneCountInString(cont)
		}
		last = b
	}
	sb.WriteString(content[from:])
	if w.eol != "\n" && strings.HasSuffix(tail, "\n") {
		tail = strings.TrimSuffix(tail, "\n") + w.eol
	}
	sb.WriteString(tail)
	out.Disk = sb.String()
	return out
}

/*
continuation is the prefix for the lines after the first. Quote markers have
to be repeated; list markers become the indentation that keeps the line
inside the item.
*/
func continuation(prefix string) string {
	b := []byte(prefix)
	for i, c := range b {
		if c != '>' && c != '\t' {
			b[i] = ' '
		}
	}
	return string(b)
}

// candidates are the offsets in content of spaces a line may be broken at.
func (w wrapper) candidates(content string, start int) []int {
	var out []int
	for i := 1; i+1 < len(content); i++ {
		if content[i] != ' ' || content[i-1] == ' ' || content[i+1] == ' ' {
			continue
		}
		if content[i-1] == '\\' {
			continue // a backslash before a newline is a hard break
		}
		if w.inText(w.base+start+i) && safeStart(content[i+1:]) {
			out = append(out, i)
		}
	}
	return out
}

func (w wrapper) inText(off int) bool {
	for _, r := range w.ranges {
		if r.start <= off && off < r.end {
			return true
		}
	}
	return false
}

/*
safeStart reports whether text can begin a line without being read as the
start of a different block. It is deliberately conservative: refusing a break
costs a slightly ragged line, allowing a bad one changes the document.
*/
func safeStart(s string) bool {
	if strings.ContainsRune("#>-+*=|<~`_:[\\", rune(s[0])) {
		return false
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i == 0 || i == len(s) || (s[i] != '.' && s[i] != ')')
}
