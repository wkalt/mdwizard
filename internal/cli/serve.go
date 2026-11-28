package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/wkalt/mdwizard/internal/hub"
	"github.com/wkalt/mdwizard/internal/server"
	"github.com/wkalt/mdwizard/internal/store"
	"github.com/wkalt/mdwizard/internal/watch"
	"github.com/wkalt/mdwizard/web"
)

func runServe(e *env, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:0", "")
	wrapFlag := fs.String("wrap", "auto", "")
	rest, err := e.parse(fs, serveUsage, args)
	if err != nil {
		return err
	}
	dir := "."
	if len(rest) > 0 {
		dir = rest[0]
	}
	wrap, err := parseWrap(*wrapFlag)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, e, dir, *addr, wrap)
}

// parseWrap reads --wrap: nil means infer, zero means never.
func parseWrap(s string) (*int, error) {
	switch s {
	case "auto", "":
		return nil, nil
	case "off":
		zero := 0
		return &zero, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 20 {
		return nil, fmt.Errorf(`--wrap takes "auto", "off" or a column of 20 or more, not %q`, s)
	}
	return &n, nil
}

// prepare makes the state directory. It ignores itself in git, so serving a
// repository never dirties it.
func prepare(dir string) (root, state string, err error) {
	root, err = filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("failed to resolve %s: %w", dir, err)
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", "", fmt.Errorf("failed to open %s: %w", dir, err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("%s is not a directory", dir)
	}
	state = filepath.Join(root, stateDir)
	if err := os.MkdirAll(state, 0o700); err != nil {
		return "", "", fmt.Errorf("failed to create %s: %w", state, err)
	}
	ignore := filepath.Join(state, ".gitignore")
	if _, err := os.Stat(ignore); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(ignore, []byte("*\n"), 0o644); err != nil {
			return "", "", fmt.Errorf("failed to write %s: %w", ignore, err)
		}
	}
	return root, state, nil
}

func serve(ctx context.Context, e *env, dir, addr string, wrap *int) error {
	root, state, err := prepare(dir)
	if err != nil {
		return err
	}
	if c, err := connect(root); err == nil && c.server.Root == root {
		return fmt.Errorf("a server is already running for %s at %s", root, c.server.URL)
	}
	db, err := store.Open(filepath.Join(state, "mdwizard.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	h, err := hub.New(hub.Config{Root: root, DB: db, Wrap: wrap})
	if err != nil {
		return err
	}
	if err := h.Scan(); err != nil {
		return err
	}
	w, err := watch.New(watch.Options{
		Root: root, Sink: h, Accept: hub.IsMarkdown, Skip: hub.SkipDir,
		Report: func(err error) { log.Printf("mdwizard: %v", err) },
	})
	if err != nil {
		return err
	}
	go w.Run(ctx)
	sess, err := loadSession(state)
	if err != nil {
		return err
	}
	ln, err := listen(addr, sess.Port)
	if err != nil {
		return err
	}
	sess.Port = ln.Addr().(*net.TCPAddr).Port
	if err := sess.save(state); err != nil {
		return err
	}
	return run(ctx, e, h, ln, root, state, sess.Token)
}

/*
session is what a served directory keeps from one run of the server to the
next: the token and the port. With both unchanged, a browser tab left open
across a restart reconnects by itself and carries on, with whatever was typed
in the meantime.
*/
type session struct {
	Token string `json:"token"`
	Port  int    `json:"port"`
}

func loadSession(state string) (session, error) {
	var s session
	raw, err := os.ReadFile(filepath.Join(state, "session.json"))
	if err == nil && json.Unmarshal(raw, &s) == nil && s.Token != "" {
		return s, nil
	}
	token, err := newToken()
	return session{Token: token}, err
}

func (s session) save(state string) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("failed to encode session: %w", err)
	}
	path := filepath.Join(state, "session.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return os.Chmod(path, 0o600)
}

// listen binds addr. When addr leaves the port open, the port used last
// time is tried first.
func listen(addr string, last int) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("failed to read address %s: %w", addr, err)
	}
	if port == "0" && last > 0 {
		if ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(last))); err == nil {
			return ln, nil
		}
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("failed to listen on %s: %w", addr, err)
	}
	return ln, nil
}

func run(ctx context.Context, e *env, h *hub.Hub, ln net.Listener, root, state, token string) error {
	tcp := ln.Addr().(*net.TCPAddr)
	sf := serverFile{URL: "http://" + localHost(tcp), Token: token, PID: os.Getpid(), Root: root}
	path := filepath.Join(state, "server.json")
	if err := writeServerFile(path, sf); err != nil {
		return err
	}
	defer os.Remove(path)
	srv := &http.Server{Handler: server.New(server.Config{Hub: h, Token: token, Listener: ln, Assets: web.Dist()}).Handler()}
	banner(e, sf, tcp)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return fmt.Errorf("failed to serve: %w", err)
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
	_ = srv.Close()
	return h.Close()
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// localHost is the address the CLI and a local browser reach the server at.
func localHost(a *net.TCPAddr) string {
	host := a.IP.String()
	if a.IP.IsUnspecified() {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(a.Port))
}

func writeServerFile(path string, sf serverFile) error {
	raw, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode server file: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return os.Chmod(path, 0o600)
}

func banner(e *env, sf serverFile, a *net.TCPAddr) {
	fmt.Fprintf(e.stdout, "mdwizard serving %s\n", sf.Root)
	fmt.Fprintf(e.stdout, "  URL:   %s/?token=%s\n", sf.URL, sf.Token)
	fmt.Fprintf(e.stdout, "  Guide: mdwizard guide\n")
	if !a.IP.IsLoopback() {
		fmt.Fprintf(e.stderr, "mdwizard: warning: listening on %s, not only this machine. "+
			"Anyone on the network who has the URL can read and edit these files.\n", a)
	}
}
