package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/coder/websocket"

	"github.com/wkalt/mdwizard/internal/crdt"
	"github.com/wkalt/mdwizard/internal/hub"
)

// inbound is a message from a browser.
type inbound struct {
	Type  string    `json:"t"`
	Path  string    `json:"path"`
	Have  int64     `json:"have"`
	Ops   []crdt.Op `json:"ops"`
	ID    int64     `json:"id"`
	Start crdt.ID   `json:"start"`
	End   crdt.ID   `json:"end"`
	Body  string    `json:"body"`
}

// failure tells a browser that one of its messages was refused.
type failure struct {
	Type  string `json:"t"`
	Path  string `json:"path,omitempty"`
	Error string `json:"error"`
}

// clientID is the shape of a browser's CRDT client ID. It is ASCII so that
// Go and JavaScript order IDs the same way.
var clientID = regexp.MustCompile(`^[a-z0-9]{6,16}$`)

const maxMessage = 16 << 20

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	client := r.URL.Query().Get("client")
	if !clientID.MatchString(client) || client == hub.ReplicaID {
		fail(w, errBadRequest)
		return
	}
	// The Origin check has been done by guard, against the same host set.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxMessage)
	sub := s.cfg.Hub.Subscribe(client)
	defer s.cfg.Hub.Unsubscribe(sub)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	out := make(chan any, 64)
	go s.read(ctx, cancel, conn, sub, out)
	s.write(ctx, conn, sub, out)
}

// write is the only goroutine that writes to the connection.
func (s *Server) write(ctx context.Context, conn *websocket.Conn, sub *hub.Subscriber, out <-chan any) {
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		var msg any
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.C:
			if !ok {
				conn.Close(websocket.StatusPolicyViolation, "fell behind")
				return
			}
			msg = ev
		case msg = <-out:
		case <-ping.C:
			if conn.Ping(ctx) != nil {
				return
			}
			continue
		}
		raw, err := json.Marshal(msg)
		if err != nil || conn.Write(ctx, websocket.MessageText, raw) != nil {
			return
		}
	}
}

func (s *Server) read(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, sub *hub.Subscriber, out chan<- any) {
	defer cancel()
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var in inbound
		if err := json.Unmarshal(raw, &in); err != nil {
			continue
		}
		reply, err := s.dispatch(sub, in)
		if err != nil {
			reply = failure{Type: "error", Path: in.Path, Error: err.Error()}
		}
		if reply == nil {
			continue
		}
		select {
		case out <- reply:
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) dispatch(sub *hub.Subscriber, in inbound) (any, error) {
	h := s.cfg.Hub
	switch in.Type {
	case "open":
		return h.Open(sub, in.Path, in.Have)
	case "leave":
		h.Leave(sub, in.Path)
	case "ops":
		return nil, h.ApplyOps(sub, in.Path, in.Ops, in.ID)
	case "comment":
		_, err := h.CreateThread(hub.NewThread{Path: in.Path, Start: in.Start, End: in.End, Body: in.Body})
		return nil, err
	}
	return nil, nil
}
