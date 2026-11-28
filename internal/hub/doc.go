package hub

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/store"
	"github.com/wkalt/mdwizard/internal/wrap"
)

// doc is one loaded document.
type doc struct {
	path string
	abs  string
	rec  store.Document
	crdt *crdt.Doc
	// proj and disk are the file as last read or written.
	proj *wrap.Projection
	disk string
	// width is the inferred wrap width; it is kept while a file gives no
	// evidence, so a document does not forget how it was wrapped.
	width int
	seq   int64
	// snapSeq is the sequence number the stored snapshot covers.
	snapSeq int64
	// pending is the author of changes not yet written to the file.
	pending string
	recent  []baseState
	threads []*anchor
	timer   *time.Timer
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (d *doc) stopTimer() {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

// get returns the loaded document for path, loading it if needed.
func (h *Hub) get(path string) (*doc, error) {
	if d, ok := h.docs[path]; ok {
		return d, nil
	}
	abs, err := h.resolveDoc(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	d, err := h.load(path, abs, string(raw))
	if err != nil {
		return nil, err
	}
	h.docs[path] = d
	return d, nil
}

/*
load brings a document into memory and reconciles it with its file.

Three things can be true of the file. It can match the stored CRDT state, in
which case there is nothing to do. It can be exactly what the server last
wrote, with the CRDT ahead of it: the server stopped between storing an edit
and writing it out, and the file needs writing. Otherwise somebody changed it
while the server was not looking, and it is taken in as an agent edit.
*/
func (h *Hub) load(path, abs, disk string) (*doc, error) {
	rec, err := h.cfg.DB.EnsureDocument(path)
	if err != nil {
		return nil, err
	}
	d := &doc{path: path, abs: abs, rec: rec, snapSeq: rec.Seq, seq: rec.Seq}
	if err := h.restore(d); err != nil {
		return nil, err
	}
	d.proj, d.disk = wrap.FromDisk(disk), disk
	d.width, _ = wrap.InferWidth(disk)
	if err := h.loadAnchors(d); err != nil {
		return nil, err
	}
	if d.crdt.Text() == d.proj.Logical() {
		d.remember()
		return d, h.ensureVersion(d)
	}
	if rec.DiskHash == hashOf(disk) {
		d.pending = AuthorUser
		return d, h.write(d)
	}
	d.proj, d.disk = wrap.FromDisk(""), ""
	if v, ok, err := h.cfg.DB.LatestVersion(rec.ID); err != nil {
		return nil, err
	} else if ok {
		d.recent = append(d.recent, baseState{text: wrap.FromDisk(v.Content).Logical()})
	}
	return d, h.ingest(d, disk)
}

// restore rebuilds the CRDT from the stored snapshot and the ops after it.
func (h *Hub) restore(d *doc) error {
	var state []crdt.Op
	if len(d.rec.State) > 0 {
		if err := json.Unmarshal(d.rec.State, &state); err != nil {
			return fmt.Errorf("failed to decode state of %s: %w", d.path, err)
		}
	}
	d.crdt = crdt.Load(replica, state)
	batches, err := h.cfg.DB.OpsAfter(d.rec.ID, d.rec.Seq)
	if err != nil {
		return err
	}
	for _, b := range batches {
		var ops []crdt.Op
		if err := json.Unmarshal(b.Data, &ops); err != nil {
			return fmt.Errorf("failed to decode ops of %s: %w", d.path, err)
		}
		for _, op := range ops {
			d.crdt.Apply(op)
		}
		d.seq = b.Seq
	}
	if len(batches) > compactAfter {
		return h.snapshot(d)
	}
	return nil
}

// compactAfter is how many stored op batches trigger a new snapshot.
const compactAfter = 500

// snapshot stores the whole CRDT state and drops the batches it covers.
func (h *Hub) snapshot(d *doc) error {
	if d.snapSeq == d.seq && len(d.rec.State) > 0 {
		return nil
	}
	state, err := json.Marshal(d.crdt.State())
	if err != nil {
		return fmt.Errorf("failed to encode state of %s: %w", d.path, err)
	}
	if err := h.cfg.DB.SaveSnapshot(d.rec.ID, d.seq, state); err != nil {
		return err
	}
	d.snapSeq, d.rec.State = d.seq, state
	return nil
}

// readFile returns a document's file content; ok is false if it is gone.
func readFile(abs string) (string, bool, error) {
	raw, err := os.ReadFile(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to read %s: %w", abs, err)
	}
	return string(raw), true, nil
}
