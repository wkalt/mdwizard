package crdt

import "strings"

// item is a run of units with consecutive clocks, stored together.
type item struct {
	id     ID
	parent *ID
	text   []uint16
	n      int
	dead   bool
}

// Doc is one replica.
type Doc struct {
	client  string
	clock   uint64
	items   []item
	pending []Op
}

// NewDoc returns an empty replica that will author units as client.
func NewDoc(client string) *Doc {
	return &Doc{client: client}
}

// Text returns the visible text.
func (d *Doc) Text() string {
	var sb strings.Builder
	for i := range d.items {
		if !d.items[i].dead {
			sb.WriteString(decode(d.items[i].text))
		}
	}
	return sb.String()
}

// Len is the visible length in units.
func (d *Doc) Len() int {
	return d.offset(len(d.items))
}

// Pending reports how many ops are waiting for a unit they depend on.
func (d *Doc) Pending() int {
	return len(d.pending)
}

// find returns the item holding the unit and the unit's offset within it.
func (d *Doc) find(id ID) (int, int, bool) {
	for i := range d.items {
		it := &d.items[i]
		if it.id.Client != id.Client || id.Clock < it.id.Clock {
			continue
		}
		if off := id.Clock - it.id.Clock; off < uint64(it.n) {
			return i, int(off), true
		}
	}
	return 0, 0, false
}

// offset is the visible position of the start of item idx.
func (d *Doc) offset(idx int) int {
	pos := 0
	for i := 0; i < idx; i++ {
		if !d.items[i].dead {
			pos += d.items[i].n
		}
	}
	return pos
}

// split makes a new item begin at unit off of item idx.
func (d *Doc) split(idx, off int) {
	left := d.items[idx]
	parent := left.id.plus(off - 1)
	right := item{id: left.id.plus(off), parent: &parent, n: left.n - off, dead: left.dead}
	if !left.dead {
		right.text = append([]uint16{}, left.text[off:]...)
		left.text = left.text[:off:off]
	}
	left.n = off
	d.items = append(d.items, item{})
	copy(d.items[idx+2:], d.items[idx+1:])
	d.items[idx], d.items[idx+1] = left, right
}

// locate returns the item and offset of the visible unit at pos.
func (d *Doc) locate(pos int) (int, int, bool) {
	for i := range d.items {
		it := &d.items[i]
		if it.dead {
			continue
		}
		if pos < it.n {
			return i, pos, true
		}
		pos -= it.n
	}
	return 0, 0, false
}

// IDAt returns the ID of the visible unit at pos.
func (d *Doc) IDAt(pos int) (ID, bool) {
	idx, off, ok := d.locate(pos)
	if !ok {
		return ID{}, false
	}
	return d.items[idx].id.plus(off), true
}

/*
PosOf returns the visible position of a unit. For a deleted unit it returns
the position the unit would occupy, with alive false. That is how an anchor
keeps a meaningful place after the text under it is gone.
*/
func (d *Doc) PosOf(id ID) (pos int, alive, ok bool) {
	idx, off, ok := d.find(id)
	if !ok {
		return 0, false, false
	}
	if d.items[idx].dead {
		return d.offset(idx), false, true
	}
	return d.offset(idx) + off, true, true
}
