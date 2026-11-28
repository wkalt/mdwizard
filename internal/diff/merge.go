package diff

import "strings"

/*
Merge3 applies to ours the changes that theirs made relative to base.

Changes that do not touch each other are both applied. Where they collide,
our side of the region is kept and the text theirs inserted there is placed
after it: neither side's writing is dropped, and the duplication is left
visible for someone to clean up.
*/
func Merge3(base, ours, theirs string) string {
	eo, et := Text(base, ours), Text(base, theirs)
	u := toUnits(base)
	var sb strings.Builder
	at, i, j := 0, 0, 0
	for i < len(eo) || j < len(et) {
		c := nextCluster(eo, et, i, j)
		sb.WriteString(fromUnits(u[at:c.start]))
		sb.WriteString(c.resolve(u, eo[i:c.i], et[j:c.j]))
		at, i, j = c.end, c.i, c.j
	}
	sb.WriteString(fromUnits(u[at:]))
	return sb.String()
}

// cluster is a maximal group of edits from both sides that touch each other.
type cluster struct {
	start, end int
	i, j       int
}

func nextCluster(eo, et []TextEdit, i, j int) cluster {
	c := cluster{i: i, j: j}
	first := pickFirst(eo, et, i, j)
	c.start, c.end = first.Pos, first.Pos+first.Del
	for grown := true; grown; {
		grown = false
		for c.i < len(eo) && eo[c.i].Pos <= c.end {
			c.end = max(c.end, eo[c.i].Pos+eo[c.i].Del)
			c.i++
			grown = true
		}
		for c.j < len(et) && et[c.j].Pos <= c.end {
			c.end = max(c.end, et[c.j].Pos+et[c.j].Del)
			c.j++
			grown = true
		}
	}
	return c
}

func pickFirst(eo, et []TextEdit, i, j int) TextEdit {
	if j >= len(et) {
		return eo[i]
	}
	if i >= len(eo) || et[j].Pos < eo[i].Pos {
		return et[j]
	}
	return eo[i]
}

func (c cluster) resolve(u []uint16, eo, et []TextEdit) string {
	if len(et) == 0 {
		return c.side(u, eo)
	}
	if len(eo) == 0 {
		return c.side(u, et)
	}
	mine, yours := c.side(u, eo), c.side(u, et)
	if mine == yours {
		return mine
	}
	var sb strings.Builder
	sb.WriteString(mine)
	for _, e := range et {
		sb.WriteString(e.Ins)
	}
	return sb.String()
}

// side is the cluster's region of base with one side's edits applied.
func (c cluster) side(u []uint16, edits []TextEdit) string {
	var sb strings.Builder
	at := c.start
	for _, e := range edits {
		sb.WriteString(fromUnits(u[at:e.Pos]))
		sb.WriteString(e.Ins)
		at = e.Pos + e.Del
	}
	sb.WriteString(fromUnits(u[at:c.end]))
	return sb.String()
}
