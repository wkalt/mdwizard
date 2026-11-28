package wrap

import (
	"sort"
	"strings"

	"github.com/wkalt/mdwizard/internal/diff"
)

/*
Update returns the projection of new logical text. Lines that are unchanged
keep the disk bytes they had. Changed and new lines are wrapped at width, or
written as they are when width is zero.

Wrapping is checked before it is trusted: the result is unwrapped again, and
if that does not give back the logical text exactly, the changed lines are
written unwrapped instead. A line that is too long is harmless; a line break
that changes what the document says is not.
*/
func (p *Projection) Update(logical string, width int) *Projection {
	eol := eolOf(p.Disk())
	next := p.align(logical, eol)
	if width > 0 {
		wrapped := next.wrapFresh(logical, width, eol)
		if FromDisk(wrapped.Disk()).Logical() == logical {
			return wrapped
		}
	}
	return next
}

// align carries disk bytes over for every line the two texts share.
func (p *Projection) align(logical, eol string) *Projection {
	old := make([]string, len(p.Lines))
	for i := range p.Lines {
		old[i] = p.Lines[i].Logical
	}
	lines := diff.Lines(logical)
	next := &Projection{Lines: make([]Line, 0, len(lines))}
	oi, ni := 0, 0
	for _, e := range diff.Slices(old, lines) {
		for ; oi < e.A0; oi, ni = oi+1, ni+1 {
			next.Lines = append(next.Lines, p.Lines[oi])
		}
		for ; ni < e.B1; ni++ {
			next.Lines = append(next.Lines, freshLine(lines[ni], eol))
		}
		oi = e.A1
	}
	for ; oi < len(p.Lines); oi++ {
		next.Lines = append(next.Lines, p.Lines[oi])
	}
	return next
}

func freshLine(logical, eol string) Line {
	disk := logical
	if eol != "\n" && strings.HasSuffix(disk, "\n") {
		disk = strings.TrimSuffix(disk, "\n") + eol
	}
	return Line{Logical: logical, Disk: disk, fresh: true}
}

func (p *Projection) wrapFresh(logical string, width int, eol string) *Projection {
	out := &Projection{Lines: append([]Line{}, p.Lines...)}
	starts := make([]int, len(out.Lines))
	at := 0
	for i := range out.Lines {
		starts[i] = at
		at += len(out.Lines[i].Logical)
	}
	skip := frontmatter(logical)
	for _, para := range paragraphs(logical) {
		ranges := textRanges(para.node, skip)
		for _, seg := range para.lines {
			i := sort.SearchInts(starts, seg.Start+1) - 1
			l := &out.Lines[i]
			if !l.fresh {
				continue
			}
			w := wrapper{width: width, eol: eol, ranges: ranges, base: starts[i]}
			*l = w.wrap(l.Logical, seg.Start-starts[i], seg.Stop-starts[i])
		}
	}
	return out
}
