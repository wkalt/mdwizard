package diff

import "strings"

/*
TextEdit says: at offset Pos of the old text, remove Del units and insert Ins.
Offsets are UTF-16 code units, because that is what the browser counts in and
the CRDT is shared with it. Edits are in order and all refer to the old text.
*/
type TextEdit struct {
	Pos, Del int
	Ins      string
}

/*
Text diffs two texts at word granularity. It diffs lines first and then only
tokenises inside the changed line ranges, so cost follows the size of the
change and not the size of the document.
*/
func Text(a, b string) []TextEdit {
	la, lb := Lines(a), Lines(b)
	var out []TextEdit
	pos, ai := 0, 0
	for _, e := range Slices(la, lb) {
		for ; ai < e.A0; ai++ {
			pos += Units(la[ai])
		}
		oldText := strings.Join(la[e.A0:e.A1], "")
		newText := strings.Join(lb[e.B0:e.B1], "")
		out = append(out, words(oldText, newText, pos)...)
	}
	return out
}

func words(a, b string, base int) []TextEdit {
	ta, tb := Tokens(a), Tokens(b)
	var out []TextEdit
	pos, ai := base, 0
	for _, e := range Slices(ta, tb) {
		for ; ai < e.A0; ai++ {
			pos += Units(ta[ai])
		}
		del := 0
		for ; ai < e.A1; ai++ {
			del += Units(ta[ai])
		}
		ins := strings.Join(tb[e.B0:e.B1], "")
		out = append(out, TextEdit{Pos: pos, Del: del, Ins: ins})
		pos += del
	}
	return out
}

// Distance is the number of lines that differ between a and b.
func Distance(a, b string) int {
	n := 0
	for _, e := range Slices(Lines(a), Lines(b)) {
		n += (e.A1 - e.A0) + (e.B1 - e.B0)
	}
	return n
}

// Apply returns old with the edits applied.
func Apply(old string, edits []TextEdit) string {
	u := toUnits(old)
	var sb strings.Builder
	at := 0
	for _, e := range edits {
		sb.WriteString(fromUnits(u[at:e.Pos]))
		sb.WriteString(e.Ins)
		at = e.Pos + e.Del
	}
	sb.WriteString(fromUnits(u[at:]))
	return sb.String()
}

// Segment is a run of text that is common to both sides, removed or added.
type Segment struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

// Segment ops.
const (
	Same    = "="
	Removed = "-"
	Added   = "+"
)

// Segments describes how a became b as alternating runs, for display.
func Segments(a, b string) []Segment {
	u := toUnits(a)
	var out []Segment
	add := func(op, text string) {
		if text != "" {
			out = append(out, Segment{op, text})
		}
	}
	at := 0
	for _, e := range Text(a, b) {
		add(Same, fromUnits(u[at:e.Pos]))
		add(Removed, fromUnits(u[e.Pos:e.Pos+e.Del]))
		add(Added, e.Ins)
		at = e.Pos + e.Del
	}
	add(Same, fromUnits(u[at:]))
	return out
}

// Slice returns units [from, to) of s.
func Slice(s string, from, to int) string {
	u := toUnits(s)
	from, to = max(0, min(from, len(u))), max(0, min(to, len(u)))
	if from >= to {
		return ""
	}
	return fromUnits(u[from:to])
}
