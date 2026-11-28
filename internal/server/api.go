package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wkalt/mdwizard/internal/hub"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// fail maps an error to a status and a JSON body the CLI can print.
func fail(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, hub.ErrPath):
		status = http.StatusForbidden
	case errors.Is(err, hub.ErrNoThread), errors.Is(err, fs.ErrNotExist):
		status = http.StatusNotFound
	case errors.Is(err, errBadRequest):
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

var errBadRequest = errors.New("bad request")

func idOf(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, errors.Join(errBadRequest, err)
	}
	return id, nil
}

type bodyOf struct {
	Body string `json:"body"`
}

func readBody(r *http.Request) (string, error) {
	var b bodyOf
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&b); err != nil {
		return "", errors.Join(errBadRequest, err)
	}
	return b.Body, nil
}

func (s *Server) ping(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"root": s.cfg.Hub.Root()})
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	files, err := s.cfg.Hub.Tree()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"root": filepath.Base(s.cfg.Hub.Root()), "files": files})
}

func (s *Server) threads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	views, err := s.cfg.Hub.Threads(hub.Filter{Path: q.Get("path"), All: q.Get("all") != ""})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"threads": views})
}

func (s *Server) thread(w http.ResponseWriter, r *http.Request) {
	id, err := idOf(r)
	if err != nil {
		fail(w, err)
		return
	}
	view, err := s.cfg.Hub.Thread(id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, view)
}

// act runs one of the thread actions that take an id and a message.
func (s *Server) act(w http.ResponseWriter, r *http.Request, fn func(id int64, author, body string) error) {
	id, err := idOf(r)
	if err != nil {
		fail(w, err)
		return
	}
	body, err := readBody(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := fn(id, author(r), body); err != nil {
		fail(w, err)
		return
	}
	s.thread(w, r)
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request)   { s.act(w, r, s.cfg.Hub.Reply) }
func (s *Server) resolve(w http.ResponseWriter, r *http.Request) { s.act(w, r, s.cfg.Hub.Resolve) }
func (s *Server) reopen(w http.ResponseWriter, r *http.Request)  { s.act(w, r, s.cfg.Hub.Reopen) }

// maxWait caps one long poll. The CLI polls again, so a wait can outlast it.
const maxWait = 30 * time.Second

func (s *Server) wait(w http.ResponseWriter, r *http.Request) {
	timeout := maxWait
	if secs, err := strconv.ParseFloat(r.URL.Query().Get("timeout"), 64); err == nil && secs >= 0 {
		timeout = min(maxWait, time.Duration(secs*float64(time.Second)))
	}
	views, err := s.cfg.Hub.Wait(r.Context(), max(timeout, time.Millisecond))
	if err != nil {
		fail(w, err)
		return
	}
	if views == nil {
		views = []hub.ThreadView{}
	}
	writeJSON(w, map[string]any{"threads": views})
}

func (s *Server) versions(w http.ResponseWriter, r *http.Request) {
	versions, err := s.cfg.Hub.Versions(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"versions": versions})
}

func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	id, err := idOf(r)
	if err != nil {
		fail(w, err)
		return
	}
	content, err := s.cfg.Hub.VersionContent(id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"content": content})
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	id, err := idOf(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.cfg.Hub.Restore(id); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) diff(w http.ResponseWriter, r *http.Request) {
	a, errA := strconv.ParseInt(r.URL.Query().Get("a"), 10, 64)
	b, errB := strconv.ParseInt(r.URL.Query().Get("b"), 10, 64)
	if errA != nil || errB != nil {
		fail(w, errors.Join(errBadRequest, errA, errB))
		return
	}
	segments, err := s.cfg.Hub.Diff(a, b)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"segments": segments})
}

// imageTypes are the only files served from the root besides the documents.
var imageTypes = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true, ".svg": true,
}

/*
file serves an image referenced by a document. SVG can carry script, so every
response is sandboxed by its own content security policy: it renders in an
<img>, and does nothing if opened directly.
*/
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	rel := r.PathValue("path")
	ext := strings.ToLower(filepath.Ext(rel))
	if !imageTypes[ext] {
		fail(w, hub.ErrPath)
		return
	}
	abs, err := s.cfg.Hub.AssetPath(rel)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(ext))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, abs)
}
