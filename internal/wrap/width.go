package wrap

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// common are the widths people wrap at. An inferred width snaps up to one.
var common = []int{72, 80, 88, 100, 120}

/*
InferWidth works out how a file is wrapped from its prose. It returns zero
for a file that is not hard-wrapped. ok is false when the file has no
paragraph long enough to tell either way.

A paragraph that spans lines is evidence of wrapping. A paragraph that sits
on one line longer than any usual width is evidence of none. The width is
taken from the lines that were broken, not the last line of each paragraph,
which is short by chance.
*/
func InferWidth(disk string) (width int, ok bool) {
	var broken []int
	wrapped, long := 0, 0
	for _, p := range paragraphs(disk) {
		lens := lineLengths(disk, p)
		if len(lens) == 1 {
			if lens[0] > common[len(common)-1] {
				long++
			}
			continue
		}
		wrapped++
		broken = append(broken, lens[:len(lens)-1]...)
	}
	if wrapped == 0 || long > wrapped {
		return 0, long > 0
	}
	sort.Ints(broken)
	return snap(broken[(len(broken)-1)*9/10]), true
}

// lineLengths measures the disk lines a paragraph occupies, splitting only
// at soft breaks so a hard break does not count as wrapping.
func lineLengths(disk string, p para) []int {
	var out []int
	for i, seg := range p.lines {
		lineStart := strings.LastIndexByte(disk[:seg.Start], '\n') + 1
		n := utf8.RuneCountInString(strings.TrimRight(disk[lineStart:seg.Stop], "\r\n"))
		soft := false
		if i > 0 {
			_, soft = softBreak(disk, p.lines[i-1], seg)
		}
		if i > 0 && !soft {
			out[len(out)-1] = max(out[len(out)-1], n)
			continue
		}
		out = append(out, n)
	}
	return out
}

func snap(n int) int {
	for _, c := range common {
		if n <= c {
			return c
		}
	}
	return n
}
