package hub

import (
	"mdwizard/internal/crdt"
	"mdwizard/internal/diff"
)

// baseState is a logical text that was on disk, which an agent may have read.
type baseState struct {
	text string
	at   int64
}

const (
	maxBases     = 64
	maxBaseBytes = 32 << 20
	// maxBaseAge bounds how long ago an agent can have read the file it is
	// now writing back. Past it, a write is taken at face value.
	maxBaseAge = 15 * 60 * 1000
)

// remember records the current disk state as a possible base.
func (d *doc) remember() {
	text := d.proj.Logical()
	if n := len(d.recent); n > 0 && d.recent[n-1].text == text {
		return
	}
	d.recent = append(d.recent, baseState{text: text, at: nowMillis()})
	size := 0
	for i := len(d.recent) - 1; i >= 0; i-- {
		size += len(d.recent[i].text)
		if len(d.recent)-i > maxBases || size > maxBaseBytes {
			d.recent = append([]baseState{}, d.recent[i+1:]...)
			return
		}
	}
}

/*
pickBase decides what an incoming file was edited from.

A file write says nothing about what its author had read. If the agent read
the file, thought, and wrote the whole thing back, diffing against the current
text would undo whatever the user typed in between. So the incoming text is
compared with each recent disk state, and the one it is closest to is taken
as its base. Ties go to the current text: a write that is no closer to
anything older is a deliberate edit of what is there now.

Distance ignores order. It only has to rank candidates, and it has to be
cheap enough to run against all of them on every file change.
*/
func (d *doc) pickBase(head, target string) string {
	best, bestDist := head, distance(head, target)
	cutoff := nowMillis() - maxBaseAge
	for i := len(d.recent) - 1; i >= 0 && bestDist > 0; i-- {
		s := d.recent[i]
		if s.at != 0 && s.at < cutoff {
			break
		}
		if dist := distance(s.text, target); dist < bestDist {
			best, bestDist = s.text, dist
		}
	}
	return best
}

/*
distance counts the tokens that are in one text and not the other. Lines the
two share are set aside first, and only the rest is tokenised: a paragraph is
one line of logical text, so two edits to one paragraph can only be told
apart below the level of the line.
*/
func distance(a, b string) int {
	lines := map[string]int{}
	for _, l := range diff.Lines(a) {
		lines[l]++
	}
	for _, l := range diff.Lines(b) {
		lines[l]--
	}
	tokens := map[string]int{}
	for l, c := range lines {
		for _, t := range diff.Tokens(l) {
			tokens[t] += c
		}
	}
	n := 0
	for _, c := range tokens {
		n += max(c, -c)
	}
	return n
}

/*
applyEdits makes edits to the replica and returns the ops. Edits are applied
last to first so the offsets of the earlier ones stay valid.
*/
func applyEdits(c *crdt.Doc, edits []diff.TextEdit) []crdt.Op {
	var ops []crdt.Op
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		ops = append(ops, c.Delete(e.Pos, e.Del)...)
		if op, ok := c.Insert(e.Pos, e.Ins); ok {
			ops = append(ops, op)
		}
	}
	return ops
}
