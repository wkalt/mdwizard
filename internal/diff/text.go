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
	return text(a, b, true)
}

func text(a, b string, tight bool) []TextEdit {
	la, lb := Lines(a), Lines(b)
	var out []TextEdit
	pos, ai := 0, 0
	for _, e := range Slices(la, lb) {
		for ; ai < e.A0; ai++ {
			pos += Units(la[ai])
		}
		oldText := strings.Join(la[e.A0:e.A1], "")
		newText := strings.Join(lb[e.B0:e.B1], "")
		out = append(out, words(oldText, newText, pos, tight)...)
	}
	return out
}

func words(a, b string, base int, tight bool) []TextEdit {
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
		removed := strings.Join(ta[e.A0:e.A1], "")
		edit := TextEdit{Pos: pos, Del: del, Ins: strings.Join(tb[e.B0:e.B1], "")}
		if tight {
			edit = narrow(edit, removed)
		}
		out = append(out, edit)
		pos += del
	}
	return out
}

/*
narrow trims from an edit whatever its removed and inserted text share at
either end, so that "colour" to "color" deletes one letter and does not
retype the word. Units that are not touched keep their identity in the CRDT,
which is what lets a comment anchored on them stay put.
*/
func narrow(e TextEdit, removed string) TextEdit {
	a, b := []rune(removed), []rune(e.Ins)
	lead := 0
	for lead < len(a) && lead < len(b) && a[lead] == b[lead] {
		lead++
	}
	trail := 0
	for trail < len(a)-lead && trail < len(b)-lead && a[len(a)-1-trail] == b[len(b)-1-trail] {
		trail++
	}
	// A couple of shared letters is chance: "quarter" and "September" both
	// end in "er". Only narrow when most of the shorter word is shared.
	if (lead+trail)*2 < min(len(a), len(b)) {
		return e
	}
	skip := Units(string(a[:lead]))
	return TextEdit{
		Pos: e.Pos + skip,
		Del: e.Del - skip - Units(string(a[len(a)-trail:])),
		Ins: string(b[lead : len(b)-trail]),
	}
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

/*
Segments describes how a became b as alternating runs, for a person to read.
It differs from Text in two ways that make it worse for merging and better
for reading: whole words are shown as changed, not the letters inside them,
and changes separated only by a space are shown as one.
*/
func Segments(a, b string) []Segment {
	u := toUnits(a)
	var out []Segment
	at := 0
	for _, e := range text(a, b, false) {
		out = join(out, fromUnits(u[at:e.Pos]), fromUnits(u[e.Pos:e.Pos+e.Del]), e.Ins)
		at = e.Pos + e.Del
	}
	if rest := fromUnits(u[at:]); rest != "" {
		out = append(out, Segment{Same, rest})
	}
	return out
}

// join appends a change and the unchanged text before it. When that text is
// only spaces and follows another change, it is folded into both.
func join(out []Segment, same, removed, added string) []Segment {
	if n := len(out); n > 0 && same != "" && strings.Trim(same, " \t") == "" {
		prev := out[n-1]
		out = out[:n-1]
		if prev.Op == Added && len(out) > 0 && out[len(out)-1].Op == Removed {
			removed, out = out[len(out)-1].Text+same+removed, out[:len(out)-1]
			added = prev.Text + same + added
		} else if prev.Op == Added {
			removed, added = same+removed, prev.Text+same+added
		} else if prev.Op == Removed {
			removed, added = prev.Text+same+removed, same+added
		} else {
			out = append(out, prev, Segment{Same, same})
		}
	} else if same != "" {
		out = append(out, Segment{Same, same})
	}
	if removed != "" {
		out = append(out, Segment{Removed, removed})
	}
	if added != "" {
		out = append(out, Segment{Added, added})
	}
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
