package hub

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/store"
)

// anchor is a thread with its position decoded.
type anchor struct {
	thread     store.Thread
	start, end crdt.ID
}

func encodeID(id crdt.ID) string {
	raw, _ := json.Marshal(id)
	return string(raw)
}

func (h *Hub) loadAnchors(d *doc) error {
	threads, err := h.cfg.DB.DocumentThreads(d.rec.ID)
	if err != nil {
		return err
	}
	d.threads = nil
	for _, t := range threads {
		a := &anchor{thread: t}
		if err := json.Unmarshal([]byte(t.StartPos), &a.start); err != nil {
			return fmt.Errorf("failed to decode anchor of thread %d: %w", t.ID, err)
		}
		if err := json.Unmarshal([]byte(t.EndPos), &a.end); err != nil {
			return fmt.Errorf("failed to decode anchor of thread %d: %w", t.ID, err)
		}
		d.threads = append(d.threads, a)
	}
	return nil
}

/*
span is the visible range an anchor covers, in units. An anchor names its
first and last unit, so text inserted between them is inside it, and when
either end is deleted the range closes in on what is left.
*/
func (d *doc) span(a *anchor) (lo, hi int) {
	lo, _, okS := d.crdt.PosOf(a.start)
	end, alive, okE := d.crdt.PosOf(a.end)
	if !okS || !okE {
		return 0, 0
	}
	if alive {
		end++
	}
	return lo, max(lo, end)
}

// spans returns the range of every open thread that has one.
func (d *doc) spans() map[*anchor][2]int {
	out := map[*anchor][2]int{}
	for _, a := range d.threads {
		if lo, hi := d.span(a); hi > lo && a.thread.Status == store.StatusOpen {
			out[a] = [2]int{lo, hi}
		}
	}
	return out
}

// nearby is how far from an anchor an edit may be and still count as
// replacing it: a rewrite often starts a word early.
const nearby = 2

/*
follow moves threads onto text that replaced what they were on. When the
agent rewrites the words a comment is attached to, the comment is about the
new words; without this it would lose its place, or keep only the part of
the rewrite that happened to fall between its old ends. before is each
thread's range in the text the edits were made to.
*/
func (h *Hub) follow(d *doc, edits []diff.TextEdit, before map[*anchor][2]int) error {
	text := d.crdt.Text()
	moved := false
	for a, was := range before {
		lo, hi, ok := d.followed(a, edits, was)
		if !ok {
			continue
		}
		if lo, hi = trim(text, lo, hi); hi <= lo {
			continue
		}
		a.start, _ = d.crdt.IDAt(lo)
		a.end, _ = d.crdt.IDAt(hi - 1)
		a.thread.StartPos, a.thread.EndPos, a.thread.Outdated = encodeID(a.start), encodeID(a.end), false
		if err := h.cfg.DB.SetAnchor(a.thread.ID, a.thread.StartPos, a.thread.EndPos, false); err != nil {
			return err
		}
		moved = true
	}
	if moved {
		h.broadcast(Event{Type: EventThreads, Path: d.path}, false)
		h.notify()
	}
	return nil
}

/*
followed works out where an anchor should be after edits deleted one or both
of its ends. With both gone it takes everything the edits touching it put in.
With one gone it keeps what survives and stretches that end over the text
that replaced it.
*/
func (d *doc) followed(a *anchor, edits []diff.TextEdit, was [2]int) (int, int, bool) {
	startAlive, endAlive := d.alive(a.start), d.alive(a.end)
	if startAlive && endAlive {
		return 0, 0, false
	}
	if !startAlive && !endAlive {
		r := replacement(edits, was[0]-nearby, was[1]+nearby)
		return r[0], r[1], r[1] > r[0]
	}
	lo, hi := d.span(a)
	if !startAlive {
		if r, ok := rewrite(edits, was[0], -1); ok {
			lo = min(lo, r[0])
		}
	}
	if !endAlive {
		if r, ok := rewrite(edits, was[1]-1, 1); ok {
			hi = max(hi, r[1])
		}
	}
	return lo, hi, true
}

/*
rewrite finds the edit that removed the unit at old offset at, and the run of
edits beside it in direction dir that are separated by no more than a space:
a rewrite of several words is one edit per word. It returns where that run
sits in the new text.
*/
func rewrite(edits []diff.TextEdit, at, dir int) ([2]int, bool) {
	k := -1
	for i, e := range edits {
		if e.Pos <= at && at < e.Pos+e.Del {
			k = i
		}
	}
	if k < 0 {
		return [2]int{}, false
	}
	first, last := k, k
	for dir < 0 && first > 0 && edits[first-1].Pos+edits[first-1].Del+nearby >= edits[first].Pos {
		first--
	}
	for dir > 0 && last+1 < len(edits) && edits[last].Pos+edits[last].Del+nearby >= edits[last+1].Pos {
		last++
	}
	shift := 0
	for _, e := range edits[:first] {
		shift += diff.Units(e.Ins) - e.Del
	}
	start := edits[first].Pos + shift
	for _, e := range edits[first:last] {
		shift += diff.Units(e.Ins) - e.Del
	}
	return [2]int{start, edits[last].Pos + shift + diff.Units(edits[last].Ins)}, true
}

func (d *doc) alive(id crdt.ID) bool {
	_, alive, _ := d.crdt.PosOf(id)
	return alive
}

// replacement is where, in the new text, the edits touching old range
// [lo, hi) put their inserted text.
func replacement(edits []diff.TextEdit, lo, hi int) [2]int {
	out := [2]int{-1, -1}
	shift := 0
	for _, e := range edits {
		n := diff.Units(e.Ins)
		if n > 0 && e.Pos < hi && e.Pos+e.Del > lo {
			if out[0] < 0 {
				out[0] = e.Pos + shift
			}
			out[1] = e.Pos + shift + n
		}
		shift += n - e.Del
	}
	return out
}

/*
reanchor is run after every change. An anchor whose ends are both alive needs
nothing: character identities do not move. One that lost an end is tightened
onto the text that survives. One with nothing left is searched for in the
text, and failing that is marked outdated.
*/
func (h *Hub) reanchor(d *doc) error {
	moved := false
	for _, a := range d.threads {
		if a.thread.Status != store.StatusOpen {
			continue
		}
		changed, err := h.reanchorOne(d, a)
		if err != nil {
			return err
		}
		moved = moved || changed
	}
	if moved {
		h.broadcast(Event{Type: EventThreads, Path: d.path}, false)
		h.notify()
	}
	return nil
}

func (h *Hub) reanchorOne(d *doc, a *anchor) (bool, error) {
	_, aliveS, _ := d.crdt.PosOf(a.start)
	_, aliveE, _ := d.crdt.PosOf(a.end)
	if aliveS && aliveE && !a.thread.Outdated {
		return false, nil
	}
	text := d.crdt.Text()
	lo, hi := d.span(a)
	lo, hi = trim(text, lo, hi)
	if hi <= lo {
		lo, hi = find(text, a.thread, lo)
	}
	if hi <= lo {
		if a.thread.Outdated {
			return false, nil
		}
		a.thread.Outdated = true
		return true, h.cfg.DB.SetAnchor(a.thread.ID, a.thread.StartPos, a.thread.EndPos, true)
	}
	a.start, _ = d.crdt.IDAt(lo)
	a.end, _ = d.crdt.IDAt(hi - 1)
	a.thread.StartPos, a.thread.EndPos, a.thread.Outdated = encodeID(a.start), encodeID(a.end), false
	return true, h.cfg.DB.SetAnchor(a.thread.ID, a.thread.StartPos, a.thread.EndPos, false)
}

// trim narrows a range of units so it neither starts nor ends in whitespace.
func trim(text string, lo, hi int) (int, int) {
	inner := diff.Slice(text, lo, hi)
	lo += diff.Units(inner) - diff.Units(strings.TrimLeft(inner, " \t\n"))
	hi -= diff.Units(inner) - diff.Units(strings.TrimRight(inner, " \t\n"))
	return lo, max(lo, hi)
}

/*
find looks for a thread's text after its anchor was deleted outright: first
the quote itself, then whatever sits between its old surroundings, then the
closest fuzzy match nearby. It returns an empty range when nothing fits.
Offsets are UTF-16 units.
*/
func find(text string, t store.Thread, near int) (int, int) {
	nearByte := len(diff.Slice(text, 0, near))
	if at := nearest(text, t.Quote, nearByte); at >= 0 {
		return units(text, at, at+len(t.Quote))
	}
	if lo, hi, ok := between(text, t, nearByte); ok {
		return units(text, lo, hi)
	}
	if lo, hi, ok := fuzzy(text, t.Quote, nearByte); ok {
		return units(text, lo, hi)
	}
	return 0, 0
}

func units(text string, lo, hi int) (int, int) {
	return diff.Units(text[:lo]), diff.Units(text[:hi])
}

// nearest returns the occurrence of needle closest to byte offset near.
func nearest(text, needle string, near int) int {
	if needle == "" {
		return -1
	}
	best := -1
	for from := 0; ; {
		i := strings.Index(text[from:], needle)
		if i < 0 {
			return best
		}
		at := from + i
		if best < 0 || abs(at-near) < abs(best-near) {
			best = at
		}
		from = at + 1
	}
}

func abs(n int) int {
	return max(n, -n)
}

// between finds text enclosed by the quote's old prefix and suffix.
func between(text string, t store.Thread, near int) (int, int, bool) {
	if len(t.Prefix) < 8 || len(t.Suffix) < 8 {
		return 0, 0, false
	}
	p := nearest(text, t.Prefix, near)
	if p < 0 {
		return 0, 0, false
	}
	lo := p + len(t.Prefix)
	s := strings.Index(text[lo:], t.Suffix)
	if s <= 0 || s > 4*len(t.Quote)+64 {
		return 0, 0, false
	}
	return lo, lo + s, true
}

const (
	fuzzyWindow = 4000
	fuzzyScore  = 0.6
)

/*
fuzzy slides a window the size of the quote over the tokens near the old
position and takes the one sharing the most tokens with it, if that is most
of them. Short quotes are skipped: two or three shared words is chance.
*/
func fuzzy(text, quote string, near int) (int, int, bool) {
	want := diff.Tokens(quote)
	if len(want) < 6 {
		return 0, 0, false
	}
	lo := lineStart(text, max(0, near-fuzzyWindow))
	hi := lineStart(text, min(len(text), near+fuzzyWindow+len(quote)))
	have := diff.Tokens(text[lo:hi])
	bestAt, bestScore := -1, 0
	for i := 0; i+len(want) <= len(have); i++ {
		if s := shared(want, have[i:i+len(want)]); s > bestScore {
			bestAt, bestScore = i, s
		}
	}
	if bestAt < 0 || float64(bestScore) < fuzzyScore*float64(len(want)) {
		return 0, 0, false
	}
	start := lo + len(strings.Join(have[:bestAt], ""))
	return start, start + len(strings.Join(have[bestAt:bestAt+len(want)], "")), true
}

func lineStart(text string, at int) int {
	if at >= len(text) {
		return len(text)
	}
	return strings.LastIndexByte(text[:at], '\n') + 1
}

func shared(a, b []string) int {
	counts := map[string]int{}
	for _, t := range a {
		counts[t]++
	}
	n := 0
	for _, t := range b {
		if counts[t] > 0 {
			counts[t]--
			n++
		}
	}
	return n
}
