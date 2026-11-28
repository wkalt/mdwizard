package crdt

// Insert adds text at visible position pos and returns the op to replicate.
func (d *Doc) Insert(pos int, text string) (Op, bool) {
	if text == "" {
		return Op{}, false
	}
	op := Op{Kind: KindInsert, ID: ID{d.client, d.clock + 1}, Text: text}
	if pos > 0 {
		id, ok := d.IDAt(pos - 1)
		if !ok {
			return Op{}, false
		}
		op.Parent = &id
	}
	d.Apply(op)
	return op, true
}

// Delete removes n visible units at pos and returns the ops to replicate.
func (d *Doc) Delete(pos, n int) []Op {
	var ops []Op
	for n > 0 {
		idx, off, ok := d.locate(pos)
		if !ok {
			break
		}
		it := &d.items[idx]
		take := min(n, it.n-off)
		op := Op{Kind: KindDelete, ID: it.id.plus(off), Len: take}
		ops = append(ops, op)
		d.Apply(op)
		n -= take
	}
	return ops
}

/*
Apply integrates an op from any replica, including this one. Ops may arrive in
any order and more than once. An op whose dependencies are missing is held
back and applied when they turn up.
*/
func (d *Doc) Apply(op Op) []Change {
	changes, ok := d.try(op)
	if !ok {
		d.pending = append(d.pending, op)
		return nil
	}
	return append(changes, d.drain()...)
}

func (d *Doc) drain() []Change {
	var out []Change
	for progress := true; progress; {
		progress = false
		waiting := d.pending
		d.pending = nil
		for _, op := range waiting {
			changes, ok := d.try(op)
			if !ok {
				d.pending = append(d.pending, op)
				continue
			}
			out = append(out, changes...)
			progress = true
		}
	}
	return out
}

func (d *Doc) try(op Op) ([]Change, bool) {
	switch op.Kind {
	case KindInsert:
		return d.insert(op)
	case KindDelete:
		return d.remove(op)
	}
	return nil, true
}

/*
have counts how many leading units of a run are already here. A run can be
partly present because another replica may have split it and sent the pieces
separately; a piece depends on the one before it, so what is present is
always a prefix.
*/
func (d *Doc) have(id ID, n int) int {
	k := 0
	for k < n {
		idx, off, ok := d.find(id.plus(k))
		if !ok {
			break
		}
		k += d.items[idx].n - off
	}
	return min(k, n)
}

func (d *Doc) insert(op Op) ([]Change, bool) {
	n := op.units()
	k := d.have(op.ID, n)
	var changes []Change
	if k < n {
		c, ok := d.integrate(op, k, n)
		if !ok {
			return nil, false
		}
		changes = c
	}
	if op.Dead {
		changes = append(changes, d.kill(op.ID, n)...)
	}
	return changes, true
}

// integrate places units k..n of the run described by op.
func (d *Doc) integrate(op Op, k, n int) ([]Change, bool) {
	parent := op.Parent
	if k > 0 {
		p := op.ID.plus(k - 1)
		parent = &p
	}
	at := 0
	if parent != nil {
		idx, off, ok := d.find(*parent)
		if !ok {
			return nil, false
		}
		if off < d.items[idx].n-1 {
			d.split(idx, off+1)
		}
		at = idx + 1
	}
	id := op.ID.plus(k)
	for at < len(d.items) && id.Less(d.items[at].id) {
		at++
	}
	it := item{id: id, parent: parent, n: n - k, dead: op.Dead}
	if !op.Dead {
		it.text = encode(op.Text)[k:]
	}
	d.items = append(d.items, item{})
	copy(d.items[at+1:], d.items[at:])
	d.items[at] = it
	d.clock = max(d.clock, op.ID.Clock+uint64(n)-1)
	if op.Dead {
		return nil, true
	}
	return []Change{{Pos: d.offset(at), Ins: decode(it.text)}}, true
}

func (d *Doc) remove(op Op) ([]Change, bool) {
	if d.have(op.ID, op.Len) < op.Len {
		return nil, false
	}
	return d.kill(op.ID, op.Len), true
}

// kill marks n present units starting at id as deleted.
func (d *Doc) kill(id ID, n int) []Change {
	var changes []Change
	for k := 0; k < n; {
		idx, off, _ := d.find(id.plus(k))
		if off > 0 {
			d.split(idx, off)
			idx++
		}
		if d.items[idx].n > n-k {
			d.split(idx, n-k)
		}
		it := &d.items[idx]
		if !it.dead {
			changes = append(changes, Change{Pos: d.offset(idx), Del: it.n})
			it.dead, it.text = true, nil
		}
		k += it.n
	}
	return changes
}
