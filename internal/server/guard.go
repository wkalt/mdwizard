package server

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/wkalt/mdwizard/internal/hub"
)

/*
hostSet is the set of Host header values the server answers to.

Checking Host is what stops DNS rebinding: a page on evil.example whose name
is re-pointed at 127.0.0.1 still sends "Host: evil.example". Bound to
loopback, only loopback names are accepted. Bound to every interface, the
server cannot know all its addresses, so it accepts any IP literal and its own
host name, never an arbitrary domain.
*/
type hostSet struct {
	port  string
	names map[string]bool
	anyIP bool
}

func newHostSet(addr *net.TCPAddr) hostSet {
	h := hostSet{port: strconv.Itoa(addr.Port), names: map[string]bool{"localhost": true}}
	if name, err := os.Hostname(); err == nil && !addr.IP.IsLoopback() {
		h.names[strings.ToLower(name)] = true
	}
	switch {
	case addr.IP.IsUnspecified():
		h.anyIP = true
	case addr.IP.IsLoopback():
		h.names["127.0.0.1"], h.names["::1"] = true, true
	default:
		h.names[addr.IP.String()] = true
	}
	return h
}

func (h hostSet) allows(hostport string) bool {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || port != h.port {
		return false
	}
	host = strings.ToLower(host)
	if h.names[host] {
		return true
	}
	return h.anyIP && net.ParseIP(host) != nil
}

/*
guard rejects requests with a foreign Host or Origin before anything else
looks at them. A browser always sends Origin on a cross-site POST and on a
WebSocket handshake, so another site cannot get past this even holding the
token; the CLI sends none.
*/
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hosts.allows(r.Host) {
			http.Error(w, "host not allowed", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !s.hosts.allows(strings.TrimPrefix(o, "http://")) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type authorKey struct{}

/*
auth requires the token, as a bearer header or as the cookie the browser was
given. Which of the two it was says who is speaking: the CLI is the agent,
the browser is the user.
*/
func (s *Server) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		author := ""
		if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && s.valid(bearer) {
			author = hub.AuthorAgent
		} else if c, err := r.Cookie(s.cookie); err == nil && s.valid(c.Value) {
			author = hub.AuthorUser
		}
		if author == "" {
			http.Error(w, "missing or wrong token", http.StatusUnauthorized)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), authorKey{}, author)))
	})
}

func (s *Server) valid(token string) bool {
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.Token)) == 1
}

func author(r *http.Request) string {
	a, _ := r.Context().Value(authorKey{}).(string)
	return a
}

/*
app serves the frontend. A request carrying ?token= swaps it for a cookie and
redirects, so the token does not stay in the address bar or the history.
*/
func (s *Server) app(w http.ResponseWriter, r *http.Request) {
	if token := r.URL.Query().Get("token"); token != "" {
		if !s.valid(token) {
			http.Error(w, "wrong token", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: s.cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		})
		q := r.URL.Query()
		q.Del("token")
		r.URL.RawQuery = q.Encode()
		http.Redirect(w, r, r.URL.String(), http.StatusFound)
		return
	}
	w.Header().Set("Content-Security-Policy",
		"default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.FileServerFS(s.cfg.Assets).ServeHTTP(w, r)
}
