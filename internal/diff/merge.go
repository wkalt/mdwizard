package diff

import "strings"

/*
Merge3 applies to ours the changes that theirs made relative to base.

It merges the way the CRDT merges two concurrent edits: text that either side
deleted is gone, and text that either side inserted is kept, ours first where
both inserted at the same place. So nobody's writing is dropped. Where both
sides rewrote the same words, both rewrites are in the result, and the
duplication is left visible for someone to clean up. An identical edit made by
both sides is applied once.
*/
func Merge3(base, ours, theirs string) string {
	eo, et := Text(base, ours), Text(base, theirs)
	u := toUnits(base)
	var sb strings.Builder
	at, i, j := 0, 0, 0
	for i < len(eo) || j < len(et) {
		e := next(eo, et, &i, &j)
		if e.Pos > at {
			sb.WriteString(fromUnits(u[at:e.Pos]))
		}
		sb.WriteString(e.Ins)
		at = max(at, e.Pos+e.Del)
	}
	sb.WriteString(fromUnits(u[at:]))
	return sb.String()
}

// next takes the edit that comes first in base from either list, and both
// when they are the same edit.
func next(eo, et []TextEdit, i, j *int) TextEdit {
	switch {
	case *j >= len(et):
		*i++
		return eo[*i-1]
	case *i >= len(eo) || et[*j].Pos < eo[*i].Pos:
		*j++
		return et[*j-1]
	}
	if eo[*i] == et[*j] {
		*j++
	}
	*i++
	return eo[*i-1]
}
