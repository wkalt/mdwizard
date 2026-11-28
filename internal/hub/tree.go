package hub

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// File is one entry of the file tree.
type File struct {
	Path string `json:"path"`
	Open int    `json:"open_threads"`
}

/*
Scan walks the root and reconciles every markdown file with what is stored.
It runs at startup. A file whose content hash matches the stored one is not
loaded, which keeps starting on a large directory fast; a file that is new or
was edited while the server was down is loaded, which records it in history.
*/
func (h *Hub) Scan() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	hashes, err := h.cfg.DB.DiskHashes()
	if err != nil {
		return err
	}
	unwritten, err := h.cfg.DB.Unwritten()
	if err != nil {
		return err
	}
	stale := map[string]bool{}
	for _, p := range unwritten {
		stale[p] = true
	}
	found := map[string]bool{}
	err = h.walk(func(rel, abs string) error {
		found[rel] = true
		raw, err := os.ReadFile(abs)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", rel, err)
		}
		if hash, ok := hashes[rel]; ok && hash == hashOf(string(raw)) && !stale[rel] {
			return nil
		}
		return h.touch(rel)
	})
	if err != nil {
		return err
	}
	h.files = found
	return h.forget(hashes, found)
}

// touch loads a document to reconcile it, and unloads it again if it was
// not already in use.
func (h *Hub) touch(rel string) error {
	_, loaded := h.docs[rel]
	if _, err := h.get(rel); err != nil {
		return err
	}
	if !loaded {
		delete(h.docs, rel)
	}
	return nil
}

// forget marks documents deleted whose files have gone.
func (h *Hub) forget(known map[string]string, found map[string]bool) error {
	for p := range known {
		if found[p] {
			continue
		}
		rec, err := h.cfg.DB.DocumentByPath(p)
		if err != nil {
			return err
		}
		if err := h.cfg.DB.MarkDeleted(rec.ID); err != nil {
			return err
		}
	}
	return nil
}

func (h *Hub) walk(fn func(rel, abs string) error) error {
	return filepath.WalkDir(h.cfg.Root, func(abs string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if abs != h.cfg.Root && SkipDir(e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || !IsMarkdown(e.Name()) {
			return nil
		}
		rel, err := filepath.Rel(h.cfg.Root, abs)
		if err != nil {
			return nil
		}
		return fn(filepath.ToSlash(rel), abs)
	})
}

// Tree lists the markdown files with their open thread counts.
func (h *Hub) Tree() ([]File, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	counts, err := h.cfg.DB.OpenCounts()
	if err != nil {
		return nil, err
	}
	out := make([]File, 0, len(h.files))
	for p := range h.files {
		out = append(out, File{Path: p, Open: counts[p]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

/*
FileChanged is called by the watcher when a markdown file was created or
written. rel is relative to the root.
*/
func (h *Hub) FileChanged(rel string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	abs, err := h.resolveDoc(rel)
	if err != nil {
		return nil
	}
	content, ok, err := readFile(abs)
	if err != nil || !ok {
		return err
	}
	if !h.files[rel] {
		h.files[rel] = true
		h.broadcast(Event{Type: EventTree}, false)
	}
	d, loaded := h.docs[rel]
	if !loaded {
		_, err := h.get(rel)
		return err
	}
	return h.ingest(d, content)
}

// FileRemoved is called by the watcher when a markdown file has gone.
func (h *Hub) FileRemoved(rel string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.remove(rel)
}

// DirRemoved is called by the watcher when a directory has gone, which
// takes every file under it without an event for each.
func (h *Hub) DirRemoved(rel string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for p := range h.files {
		if !strings.HasPrefix(p, rel+"/") {
			continue
		}
		if err := h.remove(p); err != nil {
			return err
		}
	}
	return nil
}

func (h *Hub) remove(rel string) error {
	if h.closed || !h.files[rel] {
		return nil
	}
	delete(h.files, rel)
	if d, ok := h.docs[rel]; ok {
		d.stopTimer()
		delete(h.docs, rel)
	}
	h.broadcast(Event{Type: EventGone, Path: rel}, true)
	h.broadcast(Event{Type: EventTree}, false)
	h.notify()
	ok, err := h.cfg.DB.HasDocument(rel)
	if err != nil || !ok {
		return err
	}
	rec, err := h.cfg.DB.DocumentByPath(rel)
	if err != nil {
		return err
	}
	return h.cfg.DB.MarkDeleted(rec.ID)
}

/*
Open subscribes a browser to a document and returns what it needs to catch
up: the op batches after have, if the server still has them, or else the
whole state. A whole state merges into whatever the browser already holds.
*/
func (h *Hub) Open(s *Subscriber, path string, have int64) (Event, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.get(path)
	if err != nil {
		return Event{}, err
	}
	s.paths[path] = true
	if have > 0 && have >= d.snapSeq && have <= d.seq {
		batches, err := h.tail(d, have)
		return Event{Type: EventSync, Path: path, Seq: d.seq, Batches: batches}, err
	}
	return Event{Type: EventDoc, Path: path, Seq: d.seq, State: d.crdt.State()}, nil
}

func (h *Hub) tail(d *doc, have int64) ([]Batch, error) {
	stored, err := h.cfg.DB.OpsAfter(d.rec.ID, have)
	if err != nil {
		return nil, err
	}
	out := make([]Batch, 0, len(stored))
	for _, b := range stored {
		batch := Batch{Seq: b.Seq}
		if err := json.Unmarshal(b.Data, &batch.Ops); err != nil {
			return nil, fmt.Errorf("failed to decode ops of %s: %w", d.path, err)
		}
		out = append(out, batch)
	}
	return out, nil
}

// Leave unsubscribes a browser from a document.
func (h *Hub) Leave(s *Subscriber, path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(s.paths, path)
}

// Text returns a document's logical text. Tests and the CLI use it.
func (h *Hub) Text(path string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, err := h.get(path)
	if err != nil {
		return "", err
	}
	return d.crdt.Text(), nil
}

// Flush writes every pending change to disk now.
func (h *Hub) Flush() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, d := range h.docs {
		if err := h.write(d); err != nil {
			return err
		}
	}
	return nil
}
