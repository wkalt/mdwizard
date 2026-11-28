package wrap

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

/*
frontmatter returns the length of a leading YAML block. The markdown parser
would read its contents as paragraphs and headings, so it is cut off before
parsing and never unwrapped or wrapped.
*/
func frontmatter(src string) int {
	if !strings.HasPrefix(src, "---\n") && !strings.HasPrefix(src, "---\r\n") {
		return 0
	}
	at := strings.IndexByte(src, '\n') + 1
	for at < len(src) {
		end := strings.IndexByte(src[at:], '\n')
		if end < 0 {
			end = len(src) - at
		} else {
			end++
		}
		line := strings.TrimRight(src[at:at+end], "\r\n \t")
		at += end
		if line == "---" || line == "..." {
			return at
		}
	}
	return 0
}

// para is one line of a paragraph: its segment and the paragraph it is in.
type para struct {
	node  ast.Node
	lines []text.Segment
}

// paragraphs returns every paragraph of src with offsets into src.
func paragraphs(src string) []para {
	skip := frontmatter(src)
	body := []byte(src[skip:])
	doc := markdown.Parser().Parse(text.NewReader(body))
	var out []para
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n.Kind() != ast.KindParagraph && n.Kind() != ast.KindTextBlock {
			return ast.WalkContinue, nil
		}
		p := para{node: n}
		ls := n.Lines()
		for i := 0; i < ls.Len(); i++ {
			s := ls.At(i)
			p.lines = append(p.lines, text.NewSegment(s.Start+skip, s.Stop+skip))
		}
		out = append(out, p)
		return ast.WalkSkipChildren, nil
	})
	return out
}

type gap struct{ start, end int }

/*
softBreaks finds the byte ranges of src that are soft line breaks: the end of
a paragraph line through to where the next line's content starts, taking in
the newline and whatever container prefix follows it.

A break is only reported when it is certainly soft. A hard break is left, and
so is anything where the bytes between the lines are not plain prefix.
*/
func softBreaks(src string) []gap {
	var out []gap
	for _, p := range paragraphs(src) {
		for i := 0; i+1 < len(p.lines); i++ {
			if g, ok := softBreak(src, p.lines[i], p.lines[i+1]); ok {
				out = append(out, g)
			}
		}
	}
	return out
}

func softBreak(src string, a, b text.Segment) (gap, bool) {
	line := src[a.Start:a.Stop]
	if !strings.HasSuffix(line, "\n") {
		return gap{}, false
	}
	content := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if strings.HasSuffix(content, "\\") || strings.HasSuffix(content, "  ") {
		return gap{}, false
	}
	if strings.Trim(src[a.Stop:b.Start], " \t>") != "" {
		return gap{}, false
	}
	kept := strings.TrimRight(content, " \t")
	if kept == "" {
		return gap{}, false
	}
	return gap{a.Start + len(kept), b.Start}, true
}

// textRanges returns the byte ranges of src, shifted by skip, covered by
// plain text nodes under n. A line may only be broken inside one of them.
func textRanges(n ast.Node, skip int) []gap {
	var out []gap
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			out = append(out, gap{t.Segment.Start + skip, t.Segment.Stop + skip})
		}
		return ast.WalkContinue, nil
	})
	return out
}

func eolOf(disk string) string {
	crlf := strings.Count(disk, "\r\n")
	if crlf > 0 && crlf*2 >= bytes.Count([]byte(disk), []byte("\n")) {
		return "\r\n"
	}
	return "\n"
}
