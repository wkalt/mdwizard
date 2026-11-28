package crdt

import (
	"bufio"
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

// replicaUnderTest is what the cross-language test needs from a replica,
// whichever language it is written in.
type replicaUnderTest interface {
	insert(pos int, text string) []Op
	delete(pos, n int) []Op
	apply(op Op)
	text() (string, int, int)
}

type goReplica struct{ doc *Doc }

func (g goReplica) insert(pos int, text string) []Op {
	op, ok := g.doc.Insert(pos, text)
	if !ok {
		return nil
	}
	return []Op{op}
}
func (g goReplica) delete(pos, n int) []Op   { return g.doc.Delete(pos, n) }
func (g goReplica) apply(op Op)              { g.doc.Apply(op) }
func (g goReplica) text() (string, int, int) { return g.doc.Text(), g.doc.Len(), g.doc.Pending() }

// tsReplica is the TypeScript implementation, running in node.
type tsReplica struct {
	t   *testing.T
	in  *json.Encoder
	out *bufio.Scanner
}

const peerScript = "../../web/.cache/crdt-peer.mjs"

func newTSReplica(t *testing.T, client string) *tsReplica {
	_, err := os.Stat(peerScript)
	require.NoError(t, err, `the TypeScript replica is not built; run "make test"`)
	cmd := exec.Command("node", peerScript)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		stdin.Close()
		_ = cmd.Wait()
	})
	r := &tsReplica{t: t, in: json.NewEncoder(stdin), out: bufio.NewScanner(stdout)}
	r.out.Buffer(make([]byte, 1<<20), 1<<24)
	r.call(map[string]any{"cmd": "new", "client": client})
	return r
}

type peerReply struct {
	Ops     []Op   `json:"ops"`
	Text    string `json:"text"`
	Len     int    `json:"len"`
	Pending int    `json:"pending"`
}

func (r *tsReplica) call(cmd map[string]any) peerReply {
	require.NoError(r.t, r.in.Encode(cmd))
	require.True(r.t, r.out.Scan(), "the TypeScript replica stopped answering")
	var reply peerReply
	require.NoError(r.t, json.Unmarshal(r.out.Bytes(), &reply))
	return reply
}

func (r *tsReplica) insert(pos int, text string) []Op {
	return r.call(map[string]any{"cmd": "insert", "pos": pos, "text": text}).Ops
}
func (r *tsReplica) delete(pos, n int) []Op {
	return r.call(map[string]any{"cmd": "delete", "pos": pos, "n": n}).Ops
}
func (r *tsReplica) apply(op Op) { r.call(map[string]any{"cmd": "apply", "op": op}) }
func (r *tsReplica) text() (string, int, int) {
	reply := r.call(map[string]any{"cmd": "text"})
	return reply.Text, reply.Len, reply.Pending
}

/*
TestCrossLanguageConvergence runs Go and TypeScript replicas together. Each
makes random concurrent edits; every op reaches every other replica in a
random order, late, and sometimes twice. When everything is delivered, all
of them must hold the same text.
*/
func TestCrossLanguageConvergence(t *testing.T) {
	words := []string{"a", "bc", "def ", "\n", "😀", "ghij", "é"}
	for seed := int64(0); seed < 12; seed++ {
		rng := rand.New(rand.NewSource(seed))
		replicas := []replicaUnderTest{
			goReplica{NewDoc("ga")}, newTSReplica(t, "ta"),
			goReplica{NewDoc("gb")}, newTSReplica(t, "tb"),
		}
		inbox := make([][]Op, len(replicas))
		deliver := func(i int, all bool) {
			for len(inbox[i]) > 0 && (all || rng.Intn(3) == 0) {
				k := rng.Intn(len(inbox[i]))
				replicas[i].apply(inbox[i][k])
				inbox[i] = append(inbox[i][:k], inbox[i][k+1:]...)
			}
		}
		for round := 0; round < 120; round++ {
			from := rng.Intn(len(replicas))
			_, n, _ := replicas[from].text()
			var ops []Op
			if n > 0 && rng.Intn(3) == 0 {
				pos := rng.Intn(n)
				ops = replicas[from].delete(pos, 1+rng.Intn(min(4, n-pos)))
			} else {
				ops = replicas[from].insert(rng.Intn(n+1), words[rng.Intn(len(words))])
			}
			for i := range replicas {
				if i == from {
					continue
				}
				for _, op := range ops {
					inbox[i] = append(inbox[i], op)
					if rng.Intn(10) == 0 {
						inbox[i] = append(inbox[i], op)
					}
				}
				deliver(i, false)
			}
		}
		want := ""
		for i, r := range replicas {
			deliver(i, true)
			text, _, pending := r.text()
			require.Zero(t, pending, "seed %d replica %d", seed, i)
			if i == 0 {
				want = text
			}
			require.Equal(t, want, text, "seed %d replica %d", seed, i)
		}
	}
}
