package crdt

/*
State returns the whole replica as insert ops in document order. Applying
them to any replica, empty or not, merges this state into it. Document order
puts every parent before its children, so none of them has to wait.
*/
func (d *Doc) State() []Op {
	ops := make([]Op, 0, len(d.items))
	for i := range d.items {
		it := &d.items[i]
		op := Op{Kind: KindInsert, ID: it.id, Parent: it.parent}
		if it.dead {
			op.Dead, op.Len = true, it.n
		} else {
			op.Text = decode(it.text)
		}
		ops = append(ops, op)
	}
	return ops
}

/*
Load builds a replica directly from a State. It trusts the ops to be in
document order, which lets it skip integration; loading a large document is
then linear rather than quadratic.
*/
func Load(client string, state []Op) *Doc {
	d := NewDoc(client)
	d.items = make([]item, 0, len(state))
	for _, op := range state {
		it := item{id: op.ID, parent: op.Parent, n: op.units(), dead: op.Dead}
		if !op.Dead {
			it.text = encode(op.Text)
		}
		d.items = append(d.items, it)
		d.clock = max(d.clock, op.ID.Clock+uint64(it.n)-1)
	}
	return d
}
