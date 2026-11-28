package hub

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/wrap"
)

func nowMillis() int64 {
	return time.Now().UnixMilli()
}

/*
ingest takes in file content that the server did not write.

A change of wrapping alone leaves the document untouched: the new line breaks
are remembered and nothing else happens. A change of content becomes ops
authored by the agent. If the content was based on an older state, it is
merged with what has happened since, the agent's file as written goes into
history, and the merged result is written back.
*/
func (h *Hub) ingest(d *doc, disk string) error {
	if disk == d.disk {
		return nil
	}
	next := wrap.FromDisk(disk)
	target, head := next.Logical(), d.crdt.Text()
	if w, ok := wrap.InferWidth(disk); ok {
		d.width = w
	}
	if target == head {
		d.proj, d.disk = next, disk
		return h.cfg.DB.SetDisk(d.rec.ID, hashOf(disk), d.seq)
	}
	if err := h.checkpoint(d, AuthorAgent); err != nil {
		return err
	}
	merged := target
	if base := d.pickBase(head, target); base != head {
		merged = diff.Merge3(base, head, target)
	}
	// The agent knows what it wrote. Nothing from before this write can be
	// the base of its next one, so the candidates start again from here:
	// with the file exactly as the agent wrote it, which it may well write
	// from again before it reads the merged result.
	d.recent = []baseState{{text: target, at: nowMillis()}}
	edits := diff.Text(head, merged)
	before := d.spans()
	ops := applyEdits(d.crdt, edits)
	if err := h.follow(d, edits, before); err != nil {
		return err
	}
	d.proj, d.disk = next, disk
	if err := h.commit(d, Batch{Ops: ops, Author: AuthorAgent}); err != nil {
		return err
	}
	if err := h.saveVersion(d, AuthorAgent, disk, merged != target); err != nil {
		return err
	}
	if merged != target {
		d.pending = AuthorAgent
		return h.write(d)
	}
	d.pending = ""
	d.remember()
	return h.cfg.DB.SetDisk(d.rec.ID, hashOf(disk), d.seq)
}

/*
commit stores a batch of ops that has already been applied to the replica and
sends it to every browser with the document open. Ops are stored before they
are sent or written to the file, so a browser never holds state the server
could lose.
*/
func (h *Hub) commit(d *doc, b Batch) error {
	if len(b.Ops) == 0 {
		return nil
	}
	data, err := json.Marshal(b.Ops)
	if err != nil {
		return fmt.Errorf("failed to encode ops for %s: %w", d.path, err)
	}
	d.seq++
	b.Seq = d.seq
	if err := h.cfg.DB.AppendOps(d.rec.ID, d.seq, data); err != nil {
		return err
	}
	h.broadcast(Event{Type: EventOps, Path: d.path, Batch: &b}, true)
	if err := h.reanchor(d); err != nil {
		return err
	}
	if d.seq-d.snapSeq > compactAfter {
		return h.snapshot(d)
	}
	return nil
}

// ApplyOps integrates ops from a browser.
func (h *Hub) ApplyOps(s *Subscriber, path string, ops []crdt.Op, id int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, op := range ops {
		if op.Kind == crdt.KindInsert && op.ID.Client == replica {
			return fmt.Errorf("failed to apply ops: client id %q is reserved", replica)
		}
	}
	d, err := h.get(path)
	if err != nil {
		return err
	}
	if err := h.checkpoint(d, AuthorUser); err != nil {
		return err
	}
	for _, op := range ops {
		d.crdt.Apply(op)
	}
	if err := h.commit(d, Batch{Ops: ops, Author: AuthorUser, Origin: s.ID, ID: id}); err != nil {
		return err
	}
	d.pending = AuthorUser
	h.schedule(d)
	return nil
}

// schedule arranges for the file to be written after the write delay.
func (h *Hub) schedule(d *doc) {
	if d.timer != nil {
		return
	}
	d.timer = time.AfterFunc(h.cfg.WriteDelay, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		d.timer = nil
		if h.closed || h.docs[d.path] != d {
			return
		}
		if err := h.write(d); err != nil {
			h.report(err)
		}
	})
}
