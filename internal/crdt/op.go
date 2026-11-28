package crdt

import "unicode/utf16"

const (
	KindInsert = "i"
	KindDelete = "d"
)

/*
Op is the unit of replication.

An insert places a run of units after Parent (nil means the start of the
document). The units take consecutive clocks from ID, and each unit after the
first has the one before it as parent. Dead marks a run that is already
deleted; it only appears when a whole state is transferred, and carries its
length in Len in place of text.

A delete removes Len units with consecutive clocks starting at ID.
*/
type Op struct {
	Kind   string `json:"k"`
	ID     ID     `json:"id"`
	Parent *ID    `json:"p,omitempty"`
	Text   string `json:"s,omitempty"`
	Len    int    `json:"n,omitempty"`
	Dead   bool   `json:"x,omitempty"`
}

// Change is the effect of an op on the visible text, in UTF-16 units.
type Change struct {
	Pos int    `json:"pos"`
	Del int    `json:"del"`
	Ins string `json:"ins"`
}

func encode(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

func decode(u []uint16) string {
	return string(utf16.Decode(u))
}

func (o Op) units() int {
	if o.Kind == KindInsert && !o.Dead {
		return len(encode(o.Text))
	}
	return o.Len
}

// ApplyChanges replays changes over text. Tests use it to check that the
// changes a replica reports describe what happened to its text.
func ApplyChanges(text string, changes []Change) string {
	u := encode(text)
	for _, c := range changes {
		next := append([]uint16{}, u[:c.Pos]...)
		next = append(next, encode(c.Ins)...)
		u = append(next, u[c.Pos+c.Del:]...)
	}
	return decode(u)
}
