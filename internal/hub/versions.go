package hub

import (
	"fmt"

	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/store"
	"github.com/wkalt/mdwizard/internal/wrap"
)

/*
checkpoint is called before author changes a document. If someone else has
changes that are not yet in a version, they get one first, so that a version
never mixes two authors' work.
*/
func (h *Hub) checkpoint(d *doc, author string) error {
	if d.pending == "" || d.pending == author {
		return nil
	}
	content := d.proj.Update(d.crdt.Text(), h.width(d)).Disk()
	prev := d.pending
	d.pending = ""
	return h.saveVersion(d, prev, content, false)
}

// ensureVersion gives a document its first version.
func (h *Hub) ensureVersion(d *doc) error {
	if _, ok, err := h.cfg.DB.LatestVersion(d.rec.ID); err != nil || ok {
		return err
	}
	return h.saveVersion(d, AuthorAgent, d.disk, false)
}

/*
saveVersion records content in history. Consecutive saves by the user with no
long pause extend a single version, so a burst of typing is one entry. The
agent's writes are separate events and each gets a version of its own. A
pinned version is one something refers to, and is never extended.
*/
func (h *Hub) saveVersion(d *doc, author, content string, pin bool) error {
	db, now, hash := h.cfg.DB, h.now(), hashOf(content)
	latest, ok, err := db.LatestVersion(d.rec.ID)
	if err != nil {
		return err
	}
	id := latest.ID
	switch {
	case ok && latest.Hash == hash:
	case ok && h.extends(latest, author, now):
		err = db.ExtendVersion(id, content, hash, now)
	default:
		id, err = db.InsertVersion(store.Version{
			DocumentID: d.rec.ID, Content: content, Hash: hash, Author: author, StartedAt: now, EndedAt: now,
		})
	}
	if err != nil || !pin {
		return err
	}
	return db.PinVersion(id)
}

func (h *Hub) extends(latest store.Version, author string, now int64) bool {
	if latest.Pinned || author != AuthorUser || latest.Author != author {
		return false
	}
	return now-latest.EndedAt < h.cfg.IdleGap.Milliseconds()
}

// pinCurrent syncs the document and returns its current version, pinned.
func (h *Hub) pinCurrent(d *doc) (int64, error) {
	if err := h.sync(d); err != nil {
		return 0, err
	}
	if err := h.ensureVersion(d); err != nil {
		return 0, err
	}
	v, _, err := h.cfg.DB.LatestVersion(d.rec.ID)
	if err != nil {
		return 0, err
	}
	return v.ID, h.cfg.DB.PinVersion(v.ID)
}

// Versions lists a document's history, oldest first.
func (h *Hub) Versions(path string) ([]store.Version, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.get(path)
	if err != nil {
		return nil, err
	}
	if err := h.sync(d); err != nil {
		return nil, err
	}
	return h.cfg.DB.Versions(d.rec.ID)
}

/*
Diff compares two versions. It compares logical text, so a paragraph that was
only re-wrapped is not a difference.
*/
func (h *Hub) Diff(a, b int64) ([]diff.Segment, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	va, err := h.cfg.DB.Version(a)
	if err != nil {
		return nil, err
	}
	vb, err := h.cfg.DB.Version(b)
	if err != nil {
		return nil, err
	}
	if va.DocumentID != vb.DocumentID {
		return nil, fmt.Errorf("failed to diff versions %d and %d: different documents", a, b)
	}
	return diff.Segments(wrap.FromDisk(va.Content).Logical(), wrap.FromDisk(vb.Content).Logical()), nil
}

// VersionContent returns the file content of one version.
func (h *Hub) VersionContent(id int64) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, err := h.cfg.DB.Version(id)
	return v.Content, err
}

/*
Restore applies an old version as a new edit on top of the current text.
History is never rewound: the state before the restore is pinned so that it
stays, and the restore becomes a version of its own with the old bytes.
*/
func (h *Hub) Restore(id int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, err := h.cfg.DB.Version(id)
	if err != nil {
		return err
	}
	rec, err := h.cfg.DB.Document(v.DocumentID)
	if err != nil {
		return err
	}
	d, err := h.get(rec.Path)
	if err != nil {
		return err
	}
	if _, err := h.pinCurrent(d); err != nil {
		return err
	}
	target := wrap.FromDisk(v.Content)
	ops := applyEdits(d.crdt, diff.Text(d.crdt.Text(), target.Logical()))
	if err := h.commit(d, Batch{Ops: ops, Author: AuthorUser}); err != nil {
		return err
	}
	d.proj, d.pending = target, AuthorUser
	if err := h.write(d); err != nil {
		return err
	}
	_, err = h.pinCurrent(d)
	return err
}
