package store

import "fmt"

const (
	StatusOpen     = "open"
	StatusResolved = "resolved"
)

// Thread is a comment thread anchored to a range of a document.
type Thread struct {
	ID                int64
	DocumentID        int64
	Status            string
	CreatedVersionID  int64
	ResolvedVersionID *int64
	Quote             string
	Prefix            string
	Suffix            string
	StartPos          string
	EndPos            string
	Outdated          bool
	CreatedAt         int64
	ResolvedAt        *int64
}

// Message is one entry in a thread.
type Message struct {
	ID        int64  `json:"id"`
	ThreadID  int64  `json:"-"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
}

const threadColumns = `id, document_id, status, created_version_id, resolved_version_id,
	quote, prefix, suffix, start_pos, end_pos, outdated, created_at, resolved_at`

func scanThread(row interface{ Scan(...any) error }) (Thread, error) {
	var t Thread
	err := row.Scan(&t.ID, &t.DocumentID, &t.Status, &t.CreatedVersionID, &t.ResolvedVersionID,
		&t.Quote, &t.Prefix, &t.Suffix, &t.StartPos, &t.EndPos, &t.Outdated, &t.CreatedAt, &t.ResolvedAt)
	return t, err
}

// CreateThread stores a new open thread and returns its id.
func (db *DB) CreateThread(t Thread) (int64, error) {
	res, err := db.sql.Exec(`INSERT INTO threads (document_id, status, created_version_id, quote, prefix,
		suffix, start_pos, end_pos, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.DocumentID, StatusOpen, t.CreatedVersionID, t.Quote, t.Prefix, t.Suffix, t.StartPos, t.EndPos, Now())
	if err != nil {
		return 0, fmt.Errorf("failed to create thread: %w", err)
	}
	return res.LastInsertId()
}

// Thread loads one thread.
func (db *DB) Thread(id int64) (Thread, error) {
	t, err := scanThread(db.sql.QueryRow(`SELECT `+threadColumns+` FROM threads WHERE id = ?`, id))
	if err != nil {
		return Thread{}, fmt.Errorf("failed to load thread %d: %w", id, err)
	}
	return t, nil
}

func (db *DB) queryThreads(where string, args ...any) ([]Thread, error) {
	rows, err := db.sql.Query(`SELECT `+threadColumns+` FROM threads `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to list threads: %w", err)
	}
	defer rows.Close()
	var out []Thread
	for rows.Next() {
		t, err := scanThread(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to read threads: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Threads lists every thread, in creation order.
func (db *DB) Threads() ([]Thread, error) {
	return db.queryThreads(``)
}

// DocumentThreads lists the threads of one document.
func (db *DB) DocumentThreads(doc int64) ([]Thread, error) {
	return db.queryThreads(`WHERE document_id = ?`, doc)
}

// SetAnchor moves a thread's anchor and records whether it still has one.
func (db *DB) SetAnchor(id int64, start, end string, outdated bool) error {
	_, err := db.sql.Exec(`UPDATE threads SET start_pos = ?, end_pos = ?, outdated = ? WHERE id = ?`,
		start, end, outdated, id)
	if err != nil {
		return fmt.Errorf("failed to move anchor of thread %d: %w", id, err)
	}
	return nil
}

// Resolve marks a thread resolved as of a version.
func (db *DB) Resolve(id, version int64) error {
	_, err := db.sql.Exec(`UPDATE threads SET status = ?, resolved_version_id = ?, resolved_at = ? WHERE id = ?`,
		StatusResolved, version, Now(), id)
	if err != nil {
		return fmt.Errorf("failed to resolve thread %d: %w", id, err)
	}
	return nil
}

// Reopen marks a resolved thread open again.
func (db *DB) Reopen(id int64) error {
	_, err := db.sql.Exec(`UPDATE threads SET status = ?, resolved_version_id = NULL, resolved_at = NULL
		WHERE id = ?`, StatusOpen, id)
	if err != nil {
		return fmt.Errorf("failed to reopen thread %d: %w", id, err)
	}
	return nil
}

// AddMessage appends a message to a thread.
func (db *DB) AddMessage(thread int64, author, body string) (Message, error) {
	m := Message{ThreadID: thread, Author: author, Body: body, CreatedAt: Now()}
	res, err := db.sql.Exec(`INSERT INTO messages (thread_id, author, body, created_at) VALUES (?, ?, ?, ?)`,
		thread, author, body, m.CreatedAt)
	if err != nil {
		return Message{}, fmt.Errorf("failed to add message to thread %d: %w", thread, err)
	}
	m.ID, err = res.LastInsertId()
	return m, err
}

// Messages lists a thread's messages in order.
func (db *DB) Messages(thread int64) ([]Message, error) {
	rows, err := db.sql.Query(`SELECT id, thread_id, author, body, created_at FROM messages
		WHERE thread_id = ? ORDER BY id`, thread)
	if err != nil {
		return nil, fmt.Errorf("failed to list messages of thread %d: %w", thread, err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.Author, &m.Body, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("failed to read messages of thread %d: %w", thread, err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// OpenCounts returns the number of open threads per document path.
func (db *DB) OpenCounts() (map[string]int, error) {
	rows, err := db.sql.Query(`SELECT d.path, COUNT(*) FROM threads t JOIN documents d ON d.id = t.document_id
		WHERE t.status = ? GROUP BY d.path`, StatusOpen)
	if err != nil {
		return nil, fmt.Errorf("failed to count open threads: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, fmt.Errorf("failed to read open thread counts: %w", err)
		}
		out[p] = n
	}
	return out, rows.Err()
}
