/*
Package wrap translates between the two forms of a document.

Disk text is the file as its author wrapped it. Logical text is what the CRDT
holds: the same content with every soft line break inside a paragraph replaced
by a space, so that where lines break is never part of the shared document.

A Projection remembers, for each logical line, the exact disk bytes it came
from. Turning edited logical text back into disk text reuses those bytes for
every line that did not change, and wraps only the lines that did.
*/
package wrap

import "strings"

// Line is one logical line and the disk text that represents it.
type Line struct {
	Logical string
	Disk    string
	// Breaks are byte offsets into Logical of the spaces that are line
	// breaks on disk. They map a logical offset to a line of the file.
	Breaks []int
	fresh  bool
}

// Projection is a document in both forms, aligned line by line.
type Projection struct {
	Lines []Line
}

// Logical returns the logical text.
func (p *Projection) Logical() string {
	var sb strings.Builder
	for i := range p.Lines {
		sb.WriteString(p.Lines[i].Logical)
	}
	return sb.String()
}

// Disk returns the disk text.
func (p *Projection) Disk() string {
	var sb strings.Builder
	for i := range p.Lines {
		sb.WriteString(p.Lines[i].Disk)
	}
	return sb.String()
}

// FromDisk builds the projection of a file's content.
func FromDisk(disk string) *Projection {
	gaps := softBreaks(disk)
	p := &Projection{}
	var cur Line
	var logical strings.Builder
	at, start := 0, 0
	flush := func(end int) {
		cur.Logical, cur.Disk = logical.String(), disk[start:end]
		p.Lines = append(p.Lines, cur)
		cur, start = Line{}, end
		logical.Reset()
	}
	for at < len(disk) {
		nl := strings.IndexByte(disk[at:], '\n')
		if nl < 0 {
			logical.WriteString(disk[at:])
			flush(len(disk))
			break
		}
		eol := at + nl
		if len(gaps) > 0 && gaps[0].start <= eol && eol < gaps[0].end {
			logical.WriteString(disk[at:gaps[0].start])
			cur.Breaks = append(cur.Breaks, logical.Len())
			logical.WriteByte(' ')
			at, gaps = gaps[0].end, gaps[1:]
			continue
		}
		logical.WriteString(strings.TrimSuffix(disk[at:eol], "\r"))
		logical.WriteByte('\n')
		at = eol + 1
		flush(at)
	}
	return p
}

/*
DiskLines returns the 1-based first and last line of the file that hold the
logical range [start, end), given in UTF-16 units.
*/
func (p *Projection) DiskLines(start, end int) (int, int) {
	first := p.diskLine(start)
	last := first
	if end > start {
		last = p.diskLine(end - 1)
	}
	return first, last
}

func (p *Projection) diskLine(off int) int {
	line := 1
	for i := range p.Lines {
		l := &p.Lines[i]
		n := units(l.Logical)
		if off < n || i == len(p.Lines)-1 {
			return line + breaksBefore(l, off)
		}
		off -= n
		line += len(l.Breaks) + 1
	}
	return line
}

func breaksBefore(l *Line, off int) int {
	n := 0
	for _, b := range l.Breaks {
		if units(l.Logical[:b]) < off {
			n++
		}
	}
	return n
}

func units(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r >= 0x10000 {
			n++
		}
	}
	return n
}
