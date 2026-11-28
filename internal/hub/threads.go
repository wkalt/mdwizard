package hub

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/diff"
	"github.com/wkalt/mdwizard/internal/store"
)

// ThreadView is a thread as the CLI and the browser see it.
type ThreadView struct {
	ID       int64  `json:"id"`
	File     string `json:"file"`
	Status   string `json:"status"`
	Outdated bool   `json:"outdated"`
	// AwaitingAgent is true when the thread is open and the user spoke last.
	AwaitingAgent bool `json:"awaiting_agent"`
	// Quote is the text the thread was started on. Text is what its anchor
	// covers now, which differs once the text has been edited.
	Quote string `json:"quote"`
	Text  string `json:"text"`
	// StartLine and EndLine are 1-based lines of the file on disk; zero
	// when the thread is outdated.
	StartLine       int             `json:"start_line"`
	EndLine         int             `json:"end_line"`
	Start           crdt.ID         `json:"start"`
	End             crdt.ID         `json:"end"`
	CreatedAt       int64           `json:"created_at"`
	ResolvedAt      *int64          `json:"resolved_at"`
	CreatedVersion  int64           `json:"created_version"`
	ResolvedVersion *int64          `json:"resolved_version"`
	Messages        []store.Message `json:"messages"`
}

// ErrNoThread is returned when a thread id does not exist.
var ErrNoThread = errors.New("no such thread")

const contextUnits = 32

// NewThread is what a browser sends to start a thread.
type NewThread struct {
	Path  string  `json:"path"`
	Start crdt.ID `json:"start"`
	End   crdt.ID `json:"end"`
	Body  string  `json:"body"`
}

/*
CreateThread starts a thread on the range between two units. The quote and
its context are read from the server's own text; the browser only says where.
*/
func (h *Hub) CreateThread(n NewThread) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.TrimSpace(n.Body) == "" {
		return 0, errors.New("failed to create thread: empty message")
	}
	d, err := h.get(n.Path)
	if err != nil {
		return 0, err
	}
	a := &anchor{start: n.Start, end: n.End}
	lo, hi := d.span(a)
	if hi <= lo {
		return 0, errors.New("failed to create thread: selection is empty or unknown")
	}
	version, err := h.pinCurrent(d)
	if err != nil {
		return 0, err
	}
	text := d.crdt.Text()
	a.thread = store.Thread{
		DocumentID: d.rec.ID, Status: store.StatusOpen, CreatedVersionID: version,
		Quote:    diff.Slice(text, lo, hi),
		Prefix:   diff.Slice(text, lo-contextUnits, lo),
		Suffix:   diff.Slice(text, hi, hi+contextUnits),
		StartPos: encodeID(n.Start), EndPos: encodeID(n.End), CreatedAt: h.now(),
	}
	if a.thread.ID, err = h.cfg.DB.CreateThread(a.thread); err != nil {
		return 0, err
	}
	if _, err := h.cfg.DB.AddMessage(a.thread.ID, AuthorUser, n.Body); err != nil {
		return 0, err
	}
	d.threads = append(d.threads, a)
	h.threadsChanged(d.path)
	return a.thread.ID, nil
}

func (h *Hub) threadsChanged(path string) {
	h.broadcast(Event{Type: EventThreads, Path: path}, false)
	h.notify()
}

// locate finds a thread's document and anchor, loading the document.
func (h *Hub) locate(id int64) (*doc, *anchor, error) {
	t, err := h.cfg.DB.Thread(id)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %d", ErrNoThread, id)
	}
	rec, err := h.cfg.DB.Document(t.DocumentID)
	if err != nil {
		return nil, nil, err
	}
	d, err := h.get(rec.Path)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range d.threads {
		if a.thread.ID == id {
			return d, a, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: %d", ErrNoThread, id)
}

// Reply adds a message to a thread without changing its status.
func (h *Hub) Reply(id int64, author, body string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.TrimSpace(body) == "" {
		return errors.New("failed to reply: empty message")
	}
	d, _, err := h.locate(id)
	if err != nil {
		return err
	}
	if _, err := h.cfg.DB.AddMessage(id, author, body); err != nil {
		return err
	}
	h.threadsChanged(d.path)
	return nil
}

/*
Resolve closes a thread, with an optional final message. The file is synced
first, so that an edit the agent made a moment ago is part of the version the
thread is resolved at, and shows in its diff.
*/
func (h *Hub) Resolve(id int64, author, body string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, a, err := h.locate(id)
	if err != nil {
		return err
	}
	version, err := h.pinCurrent(d)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) != "" {
		if _, err := h.cfg.DB.AddMessage(id, author, body); err != nil {
			return err
		}
	}
	if err := h.cfg.DB.Resolve(id, version); err != nil {
		return err
	}
	return h.refresh(d, a)
}

// Reopen opens a resolved thread again, with an optional message.
func (h *Hub) Reopen(id int64, author, body string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, a, err := h.locate(id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) != "" {
		if _, err := h.cfg.DB.AddMessage(id, author, body); err != nil {
			return err
		}
	}
	if err := h.cfg.DB.Reopen(id); err != nil {
		return err
	}
	if err := h.refresh(d, a); err != nil {
		return err
	}
	_, err = h.reanchorOne(d, a)
	return err
}

func (h *Hub) refresh(d *doc, a *anchor) error {
	t, err := h.cfg.DB.Thread(a.thread.ID)
	if err != nil {
		return err
	}
	a.thread = t
	h.threadsChanged(d.path)
	return nil
}

func (h *Hub) view(d *doc, a *anchor) (ThreadView, error) {
	t := a.thread
	msgs, err := h.cfg.DB.Messages(t.ID)
	if err != nil {
		return ThreadView{}, err
	}
	v := ThreadView{
		ID: t.ID, File: d.path, Status: t.Status, Outdated: t.Outdated, Quote: t.Quote,
		Start: a.start, End: a.end, CreatedAt: t.CreatedAt, ResolvedAt: t.ResolvedAt,
		CreatedVersion: t.CreatedVersionID, ResolvedVersion: t.ResolvedVersionID, Messages: msgs,
	}
	last := msgs[len(msgs)-1].Author
	v.AwaitingAgent = t.Status == store.StatusOpen && last != AuthorAgent
	if lo, hi := d.span(a); hi > lo && !t.Outdated {
		v.Text = diff.Slice(d.crdt.Text(), lo, hi)
		v.StartLine, v.EndLine = d.proj.DiskLines(lo, hi)
	}
	return v, nil
}

// Filter narrows a thread listing.
type Filter struct {
	// Path limits the listing to one document.
	Path string
	// All includes resolved threads.
	All bool
	// Awaiting keeps only threads waiting for the agent.
	Awaiting bool
}

/*
Threads lists threads. Every document involved is synced with its file first,
so the line numbers reported are true of the file as it is on disk now.
*/
func (h *Hub) Threads(f Filter) ([]ThreadView, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.threads(f)
}

func (h *Hub) threads(f Filter) ([]ThreadView, error) {
	paths, err := h.threadPaths(f)
	if err != nil {
		return nil, err
	}
	out := []ThreadView{}
	for _, p := range paths {
		d, err := h.get(p)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrPath) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := h.sync(d); err != nil {
			return nil, err
		}
		for _, a := range d.threads {
			v, err := h.view(d, a)
			if err != nil {
				return nil, err
			}
			if (f.All || v.Status == store.StatusOpen) && (!f.Awaiting || v.AwaitingAgent) {
				out = append(out, v)
			}
		}
	}
	return out, nil
}

// threadPaths lists the documents that have threads matching the filter.
func (h *Hub) threadPaths(f Filter) ([]string, error) {
	if f.Path != "" {
		return []string{f.Path}, nil
	}
	all, err := h.cfg.DB.Threads()
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var out []string
	for _, t := range all {
		if seen[t.DocumentID] || (!f.All && t.Status != store.StatusOpen) {
			continue
		}
		seen[t.DocumentID] = true
		rec, err := h.cfg.DB.Document(t.DocumentID)
		if err != nil {
			return nil, err
		}
		if !rec.Deleted {
			out = append(out, rec.Path)
		}
	}
	return out, nil
}

// Thread returns one thread.
func (h *Hub) Thread(id int64) (ThreadView, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	d, a, err := h.locate(id)
	if err != nil {
		return ThreadView{}, err
	}
	if err := h.sync(d); err != nil {
		return ThreadView{}, err
	}
	return h.view(d, a)
}

/*
Wait blocks until at least one thread is waiting for the agent and returns
them all. It returns nil when the timeout passes first; a zero timeout waits
until ctx is done.
*/
func (h *Hub) Wait(ctx context.Context, timeout time.Duration) ([]ThreadView, error) {
	var deadline <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		deadline = t.C
	}
	for {
		h.mu.Lock()
		views, err := h.threads(Filter{Awaiting: true})
		changed := h.changed
		h.mu.Unlock()
		if err != nil || len(views) > 0 {
			return views, err
		}
		select {
		case <-changed:
		case <-deadline:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
