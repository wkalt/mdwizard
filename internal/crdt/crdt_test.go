package crdt

import (
	"encoding/json"
	"math/rand"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

/*
conformanceCase is shared with the TypeScript tests. Ops are applied first,
then the local edits. A case without "client" only checks integration. For a
case with local edits, the generated ops must equal localOps, or ops when the
case has no remote ops of its own.
*/
type conformanceCase struct {
	Name     string  `json:"name"`
	Client   string  `json:"client"`
	Ops      []Op    `json:"ops"`
	Local    [][]any `json:"local"`
	LocalOps []Op    `json:"localOps"`
	Text     string  `json:"text"`
}

func loadCases(t *testing.T) []conformanceCase {
	raw, err := os.ReadFile("../../testdata/crdt/cases.json")
	require.NoError(t, err)
	var cases []conformanceCase
	require.NoError(t, json.Unmarshal(raw, &cases))
	return cases
}

func runLocal(d *Doc, edits [][]any) []Op {
	var ops []Op
	for _, e := range edits {
		pos := int(e[1].(float64))
		if e[0] == "i" {
			op, _ := d.Insert(pos, e[2].(string))
			ops = append(ops, op)
			continue
		}
		ops = append(ops, d.Delete(pos, int(e[2].(float64)))...)
	}
	return ops
}

func TestConformance(t *testing.T) {
	for _, c := range loadCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			if len(c.Local) == 0 {
				d := NewDoc("t")
				text := ""
				for _, op := range c.Ops {
					text = ApplyChanges(text, d.Apply(op))
				}
				assert.Equal(t, c.Text, d.Text())
				assert.Equal(t, c.Text, text, "reported changes must rebuild the text")
				assert.Zero(t, d.Pending())
				return
			}
			d := NewDoc(c.Client)
			want := c.Ops
			if c.LocalOps != nil {
				want = c.LocalOps
				for _, op := range c.Ops {
					d.Apply(op)
				}
			}
			assert.Equal(t, want, runLocal(d, c.Local))
			assert.Equal(t, c.Text, d.Text())
		})
	}
}

func TestOpJSONRoundTrip(t *testing.T) {
	parent := ID{"b", 7}
	cases := []struct {
		name string
		op   Op
		want string
	}{
		{"insert at start", Op{Kind: KindInsert, ID: ID{"a", 1}, Text: "x"}, `{"k":"i","id":["a",1],"s":"x"}`},
		{"insert with parent", Op{Kind: KindInsert, ID: ID{"a", 9}, Parent: &parent, Text: "x"}, `{"k":"i","id":["a",9],"p":["b",7],"s":"x"}`},
		{"delete", Op{Kind: KindDelete, ID: ID{"a", 2}, Len: 3}, `{"k":"d","id":["a",2],"n":3}`},
		{"dead run", Op{Kind: KindInsert, ID: ID{"a", 2}, Len: 3, Dead: true}, `{"k":"i","id":["a",2],"n":3,"x":true}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := json.Marshal(c.op)
			require.NoError(t, err)
			assert.JSONEq(t, c.want, string(raw))
			var back Op
			require.NoError(t, json.Unmarshal(raw, &back))
			assert.Equal(t, c.op, back)
		})
	}
}

func TestPositions(t *testing.T) {
	d := NewDoc("a")
	d.Insert(0, "hello world")
	d.Delete(5, 1)
	cases := []struct {
		name  string
		id    ID
		pos   int
		alive bool
		ok    bool
	}{
		{"first unit", ID{"a", 1}, 0, true, true},
		{"unit before the deletion", ID{"a", 5}, 4, true, true},
		{"deleted unit keeps its place", ID{"a", 6}, 5, false, true},
		{"unit after the deletion shifts", ID{"a", 7}, 5, true, true},
		{"unknown unit", ID{"z", 1}, 0, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pos, alive, ok := d.PosOf(c.id)
			assert.Equal(t, []any{c.pos, c.alive, c.ok}, []any{pos, alive, ok})
		})
	}
	id, ok := d.IDAt(5)
	assert.True(t, ok)
	assert.Equal(t, ID{"a", 7}, id)
	_, ok = d.IDAt(10)
	assert.False(t, ok)
}

func TestStateRoundTrip(t *testing.T) {
	a := NewDoc("a")
	a.Insert(0, "hello world")
	a.Delete(2, 3)
	a.Insert(4, "XY")

	loaded := Load("b", a.State())
	assert.Equal(t, a.Text(), loaded.Text())
	op, _ := loaded.Insert(1, "!")
	a.Apply(op)
	assert.Equal(t, a.Text(), loaded.Text())

	merged := NewDoc("c")
	for _, op := range a.State() {
		merged.Apply(op)
	}
	assert.Equal(t, a.Text(), merged.Text())
}

/*
TestStateMergesIntoDivergedReplica is the reconnect case: a replica that has
live text the other side has since deleted, plus edits of its own, takes the
other side's whole state.
*/
func TestStateMergesIntoDivergedReplica(t *testing.T) {
	server, tab := NewDoc("s"), NewDoc("t")
	first, _ := server.Insert(0, "one two three")
	tab.Apply(first)
	server.Delete(4, 4)
	mine, _ := tab.Insert(13, "!")

	for _, op := range server.State() {
		tab.Apply(op)
	}
	server.Apply(mine)
	assert.Equal(t, "one three!", server.Text())
	assert.Equal(t, server.Text(), tab.Text())
}

type peer struct {
	doc   *Doc
	inbox []Op
	text  string
}

func (p *peer) edit(rng *rand.Rand) []Op {
	n := p.doc.Len()
	if n > 0 && rng.Intn(3) == 0 {
		pos := rng.Intn(n)
		return p.doc.Delete(pos, 1+rng.Intn(min(4, n-pos)))
	}
	words := []string{"a", "bc", "def ", "\n", "😀", "ghij"}
	op, _ := p.doc.Insert(rng.Intn(n+1), words[rng.Intn(len(words))])
	return []Op{op}
}

/*
TestRandomConvergence delivers every op to every replica in a random order,
late, and sometimes twice, and expects identical text everywhere.
*/
func TestRandomConvergence(t *testing.T) {
	for seed := int64(0); seed < 300; seed++ {
		rng := rand.New(rand.NewSource(seed))
		peers := []*peer{{doc: NewDoc("a")}, {doc: NewDoc("b")}, {doc: NewDoc("c")}}
		for round := 0; round < 60; round++ {
			from := rng.Intn(len(peers))
			for _, op := range peers[from].edit(rng) {
				for i, p := range peers {
					if i != from {
						p.inbox = append(p.inbox, op)
						if rng.Intn(10) == 0 {
							p.inbox = append(p.inbox, op)
						}
					}
				}
			}
			deliverSome(rng, peers)
		}
		for _, p := range peers {
			rng.Shuffle(len(p.inbox), func(i, j int) { p.inbox[i], p.inbox[j] = p.inbox[j], p.inbox[i] })
			for _, op := range p.inbox {
				p.doc.Apply(op)
			}
			require.Zero(t, p.doc.Pending(), "seed %d", seed)
		}
		require.Equal(t, peers[0].doc.Text(), peers[1].doc.Text(), "seed %d", seed)
		require.Equal(t, peers[0].doc.Text(), peers[2].doc.Text(), "seed %d", seed)
	}
}

func deliverSome(rng *rand.Rand, peers []*peer) {
	for _, p := range peers {
		for len(p.inbox) > 0 && rng.Intn(3) == 0 {
			i := rng.Intn(len(p.inbox))
			p.doc.Apply(p.inbox[i])
			p.inbox = append(p.inbox[:i], p.inbox[i+1:]...)
		}
	}
}

func TestChangesTrackTextUnderRandomDelivery(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	src, dst := &peer{doc: NewDoc("a")}, &peer{doc: NewDoc("b")}
	var ops []Op
	for i := 0; i < 400; i++ {
		ops = append(ops, src.edit(rng)...)
	}
	rng.Shuffle(len(ops), func(i, j int) { ops[i], ops[j] = ops[j], ops[i] })
	for _, op := range ops {
		dst.text = ApplyChanges(dst.text, dst.doc.Apply(op))
		require.Equal(t, dst.doc.Text(), dst.text)
	}
	assert.Equal(t, src.doc.Text(), dst.doc.Text())
}
