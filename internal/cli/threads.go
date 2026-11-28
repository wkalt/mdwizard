package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

// apiThread is a thread as the server sends it.
type apiThread struct {
	ID            int64  `json:"id"`
	File          string `json:"file"`
	Status        string `json:"status"`
	Outdated      bool   `json:"outdated"`
	AwaitingAgent bool   `json:"awaiting_agent"`
	Quote         string `json:"quote"`
	Text          string `json:"text"`
	StartLine     int    `json:"start_line"`
	EndLine       int    `json:"end_line"`
	CreatedAt     int64  `json:"created_at"`
	ResolvedAt    *int64 `json:"resolved_at"`
	Messages      []struct {
		Author    string `json:"author"`
		Body      string `json:"body"`
		CreatedAt int64  `json:"created_at"`
	} `json:"messages"`
}

type apiThreads struct {
	Threads []apiThread `json:"threads"`
}

// message is one message as the CLI prints it.
type message struct {
	Author string `json:"author"`
	Body   string `json:"body"`
	At     string `json:"at"`
}

/*
thread is a thread as the CLI prints it. It differs from the server's form
where an agent is better served: an absolute path it can open directly,
timestamps it can read, and none of the CRDT positions.
*/
type thread struct {
	ID            int64     `json:"id"`
	File          string    `json:"file"`
	Path          string    `json:"path"`
	Status        string    `json:"status"`
	AwaitingAgent bool      `json:"awaiting_agent"`
	Outdated      bool      `json:"outdated"`
	StartLine     int       `json:"start_line"`
	EndLine       int       `json:"end_line"`
	Text          string    `json:"text"`
	Quote         string    `json:"quote"`
	CreatedAt     string    `json:"created_at"`
	ResolvedAt    *string   `json:"resolved_at"`
	Messages      []message `json:"messages"`
}

func stamp(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func present(t apiThread, root string) thread {
	out := thread{
		ID: t.ID, File: t.File, Path: filepath.Join(root, filepath.FromSlash(t.File)),
		Status: t.Status, AwaitingAgent: t.AwaitingAgent, Outdated: t.Outdated,
		StartLine: t.StartLine, EndLine: t.EndLine, Text: t.Text, Quote: t.Quote,
		CreatedAt: stamp(t.CreatedAt), Messages: []message{},
	}
	if t.ResolvedAt != nil {
		s := stamp(*t.ResolvedAt)
		out.ResolvedAt = &s
	}
	for _, m := range t.Messages {
		out.Messages = append(out.Messages, message{m.Author, m.Body, stamp(m.CreatedAt)})
	}
	return out
}

func presentAll(ts []apiThread, root string) []thread {
	out := make([]thread, 0, len(ts))
	for _, t := range ts {
		out = append(out, present(t, root))
	}
	return out
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func printThreads(w io.Writer, ts []thread, text bool) error {
	if !text {
		return printJSON(w, map[string]any{"threads": ts})
	}
	if len(ts) == 0 {
		fmt.Fprintln(w, "No threads.")
	}
	for i, t := range ts {
		if i > 0 {
			fmt.Fprintln(w)
		}
		printText(w, t)
	}
	return nil
}

func printThread(w io.Writer, t thread, text bool) error {
	if !text {
		return printJSON(w, t)
	}
	printText(w, t)
	return nil
}

func printText(w io.Writer, t thread) {
	fmt.Fprintf(w, "#%d %s [%s]\n", t.ID, location(t), state(t))
	quote := t.Text
	if quote == "" {
		quote = t.Quote
	}
	for _, line := range strings.Split(quote, "\n") {
		fmt.Fprintf(w, "  > %s\n", line)
	}
	for _, m := range t.Messages {
		body := strings.ReplaceAll(m.Body, "\n", "\n    ")
		fmt.Fprintf(w, "  %s: %s\n", m.Author, body)
	}
}

func location(t thread) string {
	switch {
	case t.StartLine == 0:
		return t.File
	case t.StartLine == t.EndLine:
		return fmt.Sprintf("%s:%d", t.File, t.StartLine)
	}
	return fmt.Sprintf("%s:%d-%d", t.File, t.StartLine, t.EndLine)
}

func state(t thread) string {
	parts := []string{t.Status}
	if t.AwaitingAgent {
		parts = append(parts, "awaiting agent")
	}
	if t.Outdated {
		parts = append(parts, "outdated")
	}
	return strings.Join(parts, ", ")
}
