/*
Package hub is the core of the server. It holds the CRDT of every open
document, integrates changes arriving from browsers and from disk, writes the
merged result back to disk, and records history.

Everything is guarded by one mutex. There is one user and one agent, so there
is nothing to gain from finer locking and a lot of ordering to get wrong.
*/
package hub

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/wkalt/mdwizard/internal/store"
)

const (
	AuthorUser  = "user"
	AuthorAgent = "agent"

	// ReplicaID is the client ID of the server's own CRDT replica. Its
	// state is persistent, so the one ID is safe to reuse across restarts.
	// No browser may use it.
	ReplicaID = "server"
	replica   = ReplicaID
)

// Config is how a Hub is set up.
type Config struct {
	Root string
	DB   *store.DB
	// Wrap is the --wrap override: nil infers per document, zero is off.
	Wrap *int
	// WriteDelay is how long changes are batched before the file is written.
	WriteDelay time.Duration
	// IdleGap is the pause after which the same author starts a new version.
	IdleGap time.Duration
	Now     func() time.Time
}

// Hub owns all document state.
type Hub struct {
	cfg     Config
	mu      sync.Mutex
	docs    map[string]*doc
	files   map[string]bool
	subs    map[*Subscriber]bool
	changed chan struct{}
	closed  bool
}

// New returns a hub over the markdown files under cfg.Root.
func New(cfg Config) (*Hub, error) {
	root, err := filepath.EvalSymlinks(cfg.Root)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve root %s: %w", cfg.Root, err)
	}
	cfg.Root = root
	if cfg.WriteDelay == 0 {
		cfg.WriteDelay = 250 * time.Millisecond
	}
	if cfg.IdleGap == 0 {
		cfg.IdleGap = 30 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Hub{
		cfg:     cfg,
		docs:    map[string]*doc{},
		files:   map[string]bool{},
		subs:    map[*Subscriber]bool{},
		changed: make(chan struct{}),
	}, nil
}

// Root is the resolved directory being served.
func (h *Hub) Root() string {
	return h.cfg.Root
}

func (h *Hub) now() int64 {
	return h.cfg.Now().UnixMilli()
}

/*
Close writes out everything pending and compacts stored CRDT state. After it
returns the hub ignores further changes.
*/
func (h *Hub) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	var first error
	for _, d := range h.docs {
		d.stopTimer()
		if err := h.write(d); err != nil && first == nil {
			first = err
		}
		if err := h.snapshot(d); err != nil && first == nil {
			first = err
		}
	}
	return first
}
