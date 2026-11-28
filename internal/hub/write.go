package hub

import (
	"log"

	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/wrap"
)

func (h *Hub) report(err error) {
	log.Printf("mdwizard: %v", err)
}

func (h *Hub) width(d *doc) int {
	if h.cfg.Wrap != nil {
		return *h.cfg.Wrap
	}
	return d.width
}

/*
write brings the file up to date with the replica.

It first looks at the file. If it is not what the server last saw, somebody
wrote it in the meantime, and that is taken in before anything is written
over it.
*/
func (h *Hub) write(d *doc) error {
	if d.pending == "" {
		return nil
	}
	if cur, ok, err := readFile(d.abs); err != nil {
		return err
	} else if ok && cur != d.disk {
		if err := h.ingest(d, cur); err != nil {
			return err
		}
		if d.pending == "" {
			return nil
		}
	}
	if err := h.normalize(d); err != nil {
		return err
	}
	next := d.proj.Update(d.crdt.Text(), h.width(d))
	disk := next.Disk()
	if err := writeAtomic(d.abs, disk); err != nil {
		return err
	}
	author := d.pending
	d.proj, d.disk, d.pending = next, disk, ""
	d.remember()
	if err := h.cfg.DB.SetDisk(d.rec.ID, hashOf(disk), d.seq); err != nil {
		return err
	}
	return h.saveVersion(d, author, disk, false)
}

/*
normalize removes soft line breaks that got into the replica, so the shared
text never carries line wrapping. Only the server does this, so two replicas
can never make the same repair at once.
*/
func (h *Hub) normalize(d *doc) error {
	text := d.crdt.Text()
	clean := wrap.FromDisk(text).Logical()
	if clean == text {
		return nil
	}
	ops := applyEdits(d.crdt, diff.Text(text, clean))
	return h.commit(d, Batch{Ops: ops, Author: d.pending})
}

// sync makes the replica and the file agree, right now, in both directions.
func (h *Hub) sync(d *doc) error {
	cur, ok, err := readFile(d.abs)
	if err != nil {
		return err
	}
	if ok {
		if err := h.ingest(d, cur); err != nil {
			return err
		}
	}
	return h.write(d)
}
