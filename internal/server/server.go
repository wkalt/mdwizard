// Package server is the HTTP and WebSocket front of the hub.
package server

import (
	"io/fs"
	"net"
	"net/http"
	"strconv"

	"github.com/wkalt/mdwizard/internal/hub"
)

// Config is what a Server needs.
type Config struct {
	Hub   *hub.Hub
	Token string
	// Listener is the bound socket; its address decides which Host
	// headers are accepted.
	Listener net.Listener
	// Assets is the built frontend: index.html and its files.
	Assets fs.FS
}

// Server serves the web UI and the API.
type Server struct {
	cfg    Config
	hosts  hostSet
	cookie string
	mux    *http.ServeMux
}

// New builds a server for an already bound listener.
func New(cfg Config) *Server {
	addr := cfg.Listener.Addr().(*net.TCPAddr)
	s := &Server{
		cfg:    cfg,
		hosts:  newHostSet(addr),
		cookie: "mdwizard_" + strconv.Itoa(addr.Port),
		mux:    http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler is the root handler, with the Host and Origin checks applied.
func (s *Server) Handler() http.Handler {
	return s.guard(s.mux)
}

func (s *Server) routes() {
	api := func(pattern string, fn http.HandlerFunc) {
		s.mux.Handle(pattern, s.auth(fn))
	}
	api("GET /api/ping", s.ping)
	api("GET /api/tree", s.tree)
	api("GET /api/threads", s.threads)
	api("GET /api/threads/{id}", s.thread)
	api("POST /api/threads/{id}/reply", s.reply)
	api("POST /api/threads/{id}/resolve", s.resolve)
	api("POST /api/threads/{id}/reopen", s.reopen)
	api("GET /api/wait", s.wait)
	api("GET /api/versions", s.versions)
	api("GET /api/versions/{id}", s.version)
	api("POST /api/versions/{id}/restore", s.restore)
	api("GET /api/diff", s.diff)
	api("GET /api/ws", s.socket)
	api("GET /files/{path...}", s.file)
	s.mux.HandleFunc("GET /", s.app)
}
