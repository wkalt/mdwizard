package hub

import "github.com/wkalt/mdwizard/internal/crdt"

// Event types sent to subscribers.
const (
	EventDoc     = "doc"     // whole state of a document
	EventSync    = "sync"    // op batches a reconnecting client missed
	EventOps     = "ops"     // one integrated batch
	EventTree    = "tree"    // the set of files changed
	EventThreads = "threads" // threads of a document changed
	EventGone    = "gone"    // a document's file was deleted
)

// Batch is one integrated set of ops with its place in the document's log.
type Batch struct {
	Seq    int64     `json:"seq"`
	Ops    []crdt.Op `json:"ops"`
	Author string    `json:"author"`
	// Origin and ID echo the sender's connection and batch number, so the
	// sender can tell its own ops have been stored.
	Origin string `json:"origin,omitempty"`
	ID     int64  `json:"id,omitempty"`
}

// Event is a message to a browser.
type Event struct {
	Type    string    `json:"t"`
	Path    string    `json:"path,omitempty"`
	Seq     int64     `json:"seq,omitempty"`
	State   []crdt.Op `json:"state,omitempty"`
	Batches []Batch   `json:"batches,omitempty"`
	Batch   *Batch    `json:"batch,omitempty"`
}

// Subscriber is one browser connection.
type Subscriber struct {
	ID    string
	C     chan Event
	paths map[string]bool
}

// Subscribe registers a connection. Events arrive on its channel.
func (h *Hub) Subscribe(id string) *Subscriber {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &Subscriber{ID: id, C: make(chan Event, 256), paths: map[string]bool{}}
	h.subs[s] = true
	return s
}

// Unsubscribe removes a connection and closes its channel.
func (h *Hub) Unsubscribe(s *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[s] {
		delete(h.subs, s)
		close(s.C)
	}
}

/*
send never blocks. A subscriber that has fallen 256 events behind is cut off;
its browser reconnects and resyncs from its last sequence number, which is
cheaper and safer than stalling everyone else behind it.
*/
func (h *Hub) send(s *Subscriber, e Event) {
	select {
	case s.C <- e:
	default:
		delete(h.subs, s)
		close(s.C)
	}
}

// broadcast sends to every subscriber, or only those with path open.
func (h *Hub) broadcast(e Event, onlyOpen bool) {
	for s := range h.subs {
		if !onlyOpen || s.paths[e.Path] {
			h.send(s, e)
		}
	}
}

// notify wakes everything blocked in Wait.
func (h *Hub) notify() {
	close(h.changed)
	h.changed = make(chan struct{})
}
