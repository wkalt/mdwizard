/*
Package crdt is a sequence CRDT over UTF-16 code units.

It is RGA: every unit has an ID and names the unit it was inserted after.
Units inserted after the same parent are ordered by descending ID. IDs are
Lamport timestamps, so a unit's ID is always greater than its parent's, which
is what makes the single left-to-right scan in integrate correct.

The TypeScript implementation in web/src/crdt must behave identically; both
are checked against testdata/crdt/cases.json.
*/
package crdt

import (
	"encoding/json"
	"fmt"
)

// ID identifies one unit. Client must be ASCII so both languages order it alike.
type ID struct {
	Client string
	Clock  uint64
}

// Less orders IDs by clock, then client.
func (a ID) Less(b ID) bool {
	if a.Clock != b.Clock {
		return a.Clock < b.Clock
	}
	return a.Client < b.Client
}

func (a ID) plus(n int) ID {
	return ID{Client: a.Client, Clock: a.Clock + uint64(n)}
}

// MarshalJSON encodes an ID as ["client", clock].
func (a ID) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{a.Client, a.Clock})
}

// UnmarshalJSON decodes ["client", clock].
func (a *ID) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != 2 {
		return fmt.Errorf("failed to decode id %s", b)
	}
	if err := json.Unmarshal(raw[0], &a.Client); err != nil {
		return fmt.Errorf("failed to decode id client: %w", err)
	}
	if err := json.Unmarshal(raw[1], &a.Clock); err != nil {
		return fmt.Errorf("failed to decode id clock: %w", err)
	}
	return nil
}
