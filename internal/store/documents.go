package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Document is one markdown file, identified by its path under the root.
type Document struct {
	ID       int64
	Path     string
	State    []byte
	Seq      int64
	DiskHash string
	Deleted  bool
}

const documentColumns = `id, path, crdt_state, crdt_seq, disk_hash, deleted_at IS NOT NULL`

func scanDocument(row interface{ Scan(...any) error }) (Document, error) {
	var d Document
	err := row.Scan(&d.ID, &d.Path, &d.State, &d.Seq, &d.DiskHash, &d.Deleted)
	return d, err
}

// EnsureDocument returns the document for path, creating or reviving it.
func (db *DB) EnsureDocument(path string) (Document, error) {
	_, err := db.sql.Exec(`INSERT INTO documents (path, created_at) VALUES (?, ?)
		ON CONFLICT(path) DO UPDATE SET deleted_at = NULL`, path, Now())
	if err != nil {
		return Document{}, fmt.Errorf("failed to ensure document %s: %w", path, err)
	}
	return db.DocumentByPath(path)
}

// DocumentByPath looks a document up. ok is false when there is none.
func (db *DB) DocumentByPath(path string) (Document, error) {
	d, err := scanDocument(db.sql.QueryRow(`SELECT `+documentColumns+` FROM documents WHERE path = ?`, path))
	if err != nil {
		return Document{}, fmt.Errorf("failed to load document %s: %w", path, err)
	}
	return d, nil
}

// HasDocument reports whether a path has ever been recorded.
func (db *DB) HasDocument(path string) (bool, error) {
	var n int
	err := db.sql.QueryRow(`SELECT COUNT(*) FROM documents WHERE path = ?`, path).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("failed to look up document %s: %w", path, err)
	}
	return n > 0, nil
}

// Document loads a document by id.
func (db *DB) Document(id int64) (Document, error) {
	d, err := scanDocument(db.sql.QueryRow(`SELECT `+documentColumns+` FROM documents WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, fmt.Errorf("failed to load document %d: not found", id)
	}
	if err != nil {
		return Document{}, fmt.Errorf("failed to load document %d: %w", id, err)
	}
	return d, nil
}

// MarkDeleted records that a document's file is gone. Its history stays.
func (db *DB) MarkDeleted(id int64) error {
	if _, err := db.sql.Exec(`UPDATE documents SET deleted_at = ? WHERE id = ?`, Now(), id); err != nil {
		return fmt.Errorf("failed to mark document %d deleted: %w", id, err)
	}
	return nil
}

/*
SetDisk records the hash of the file content last read or written, and the
op sequence number that content reflects.
*/
func (db *DB) SetDisk(id int64, hash string, seq int64) error {
	_, err := db.sql.Exec(`UPDATE documents SET disk_hash = ?, disk_seq = ? WHERE id = ?`, hash, seq, id)
	if err != nil {
		return fmt.Errorf("failed to record disk state of document %d: %w", id, err)
	}
	return nil
}

/*
Unwritten lists the documents holding ops newer than their file. That only
happens when the server stopped between storing an edit and writing it out.
*/
func (db *DB) Unwritten() ([]string, error) {
	rows, err := db.sql.Query(`SELECT path FROM documents d WHERE deleted_at IS NULL AND disk_seq <
		MAX(crdt_seq, COALESCE((SELECT MAX(seq) FROM ops WHERE document_id = d.id), 0))`)
	if err != nil {
		return nil, fmt.Errorf("failed to list unwritten documents: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("failed to read unwritten documents: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DiskHashes returns the recorded file hash of every live document by path.
func (db *DB) DiskHashes() (map[string]string, error) {
	rows, err := db.sql.Query(`SELECT path, disk_hash FROM documents WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("failed to list disk hashes: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var p, h string
		if err := rows.Scan(&p, &h); err != nil {
			return nil, fmt.Errorf("failed to read disk hashes: %w", err)
		}
		out[p] = h
	}
	return out, rows.Err()
}

// AppendOps stores one batch of CRDT ops under the next sequence number.
func (db *DB) AppendOps(id, seq int64, data []byte) error {
	_, err := db.sql.Exec(`INSERT INTO ops (document_id, seq, data) VALUES (?, ?, ?)`, id, seq, data)
	if err != nil {
		return fmt.Errorf("failed to append ops to document %d: %w", id, err)
	}
	return nil
}

// OpBatch is one stored batch of ops.
type OpBatch struct {
	Seq  int64
	Data []byte
}

// OpsAfter returns the batches with a sequence number above seq, in order.
func (db *DB) OpsAfter(id, seq int64) ([]OpBatch, error) {
	rows, err := db.sql.Query(`SELECT seq, data FROM ops WHERE document_id = ? AND seq > ? ORDER BY seq`, id, seq)
	if err != nil {
		return nil, fmt.Errorf("failed to load ops for document %d: %w", id, err)
	}
	defer rows.Close()
	var out []OpBatch
	for rows.Next() {
		var b OpBatch
		if err := rows.Scan(&b.Seq, &b.Data); err != nil {
			return nil, fmt.Errorf("failed to read ops for document %d: %w", id, err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

/*
SaveSnapshot stores the whole CRDT state as of seq and drops the op batches it
covers. A document is then loaded from the snapshot plus the batches after it.
*/
func (db *DB) SaveSnapshot(id, seq int64, state []byte) error {
	tx, err := db.sql.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin snapshot of document %d: %w", id, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE documents SET crdt_state = ?, crdt_seq = ? WHERE id = ?`, state, seq, id); err != nil {
		return fmt.Errorf("failed to save snapshot of document %d: %w", id, err)
	}
	if _, err := tx.Exec(`DELETE FROM ops WHERE document_id = ? AND seq <= ?`, id, seq); err != nil {
		return fmt.Errorf("failed to trim ops of document %d: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit snapshot of document %d: %w", id, err)
	}
	return nil
}
