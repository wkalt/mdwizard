package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// stateDir is where a served directory keeps its database and server file.
const stateDir = ".mdwizard"

// serverFile describes a running server. It is written by serve.
type serverFile struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
	Root  string `json:"root"`
}

func noServer(detail string) error {
	return &exitError{ExitNoServer, detail + `; start one with "mdwizard serve <dir>"`}
}

/*
findServer looks for a server file in dir and each of its parents, so the
commands work from anywhere inside the served directory.
*/
func findServer(dir string) (serverFile, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return serverFile{}, fmt.Errorf("failed to resolve %s: %w", dir, err)
	}
	for {
		raw, err := os.ReadFile(filepath.Join(abs, stateDir, "server.json"))
		if err == nil {
			var sf serverFile
			if err := json.Unmarshal(raw, &sf); err != nil {
				return serverFile{}, noServer("server file is unreadable")
			}
			return sf, nil
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return serverFile{}, noServer("no server running for this directory")
		}
		abs = parent
	}
}

type client struct {
	server serverFile
	http   *http.Client
}

/*
connect finds the server and checks it is really there. A server file left
behind by a killed server points at a dead address, or worse at whatever now
has that port; the ping must come back naming the same root before anything
else is sent.
*/
func connect(dir string) (*client, error) {
	sf, err := findServer(dir)
	if err != nil {
		return nil, err
	}
	c := &client{server: sf, http: &http.Client{}}
	if !c.alive() {
		return nil, noServer("the server for " + sf.Root + " is not running")
	}
	return c, nil
}

func (c *client) alive() bool {
	quick := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest(http.MethodGet, c.server.URL+"/api/ping", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+c.server.Token)
	resp, err := quick.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var pong struct {
		Root string `json:"root"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&pong) != nil {
		return false
	}
	return pong.Root == c.server.Root
}

// call makes an API request and decodes the JSON answer into out.
func (c *client) call(method, path string, body, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to encode request: %w", err)
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.server.URL+path, payload)
	if err != nil {
		return fmt.Errorf("failed to build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.server.Token)
	resp, err := c.http.Do(req)
	if err != nil {
		return noServer("lost contact with the server")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return apiError(resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}
	return nil
}

func apiError(status int, raw []byte) error {
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		return errors.New(e.Error)
	}
	return fmt.Errorf("server answered %d: %s", status, bytes.TrimSpace(raw))
}
