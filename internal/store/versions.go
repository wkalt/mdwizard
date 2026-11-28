package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Version is a snapshot of a document's disk text.
type Version struct {
	ID         int64  `json:"id"`
	DocumentID int64  `json:"-"`
	Content    string `json:"-"`
	Hash       string `json:"-"`
	Author     string `json:"author"`
	Pinned     bool   `json:"-"`
	StartedAt  int64  `json:"started_at"`
	EndedAt    int64  `json:"ended_at"`
}

const versionColumns = `id, document_id, content, hash, author, pinned, started_at, ended_at`

func scanVersion(row interface{ Scan(...any) error }) (Version, error) {
	var v Version
	err := row.Scan(&v.ID, &v.DocumentID, &v.Content, &v.Hash, &v.Author, &v.Pinned, &v.StartedAt, &v.EndedAt)
	return v, err
}

// LatestVersion returns the newest version of a document, if it has any.
func (db *DB) LatestVersion(doc int64) (Version, bool, error) {
	v, err := scanVersion(db.sql.QueryRow(
		`SELECT `+versionColumns+` FROM versions WHERE document_id = ? ORDER BY id DESC LIMIT 1`, doc))
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, false, nil
	}
	if err != nil {
		return Version{}, false, fmt.Errorf("failed to load latest version of document %d: %w", doc, err)
	}
	return v, true, nil
}

// Version loads one version.
func (db *DB) Version(id int64) (Version, error) {
	v, err := scanVersion(db.sql.QueryRow(`SELECT `+versionColumns+` FROM versions WHERE id = ?`, id))
	if err != nil {
		return Version{}, fmt.Errorf("failed to load version %d: %w", id, err)
	}
	return v, nil
}

// Versions lists a document's versions, oldest first, without their content.
func (db *DB) Versions(doc int64) ([]Version, error) {
	rows, err := db.sql.Query(`SELECT id, document_id, '', hash, author, pinned, started_at, ended_at
		FROM versions WHERE document_id = ? ORDER BY id`, doc)
	if err != nil {
		return nil, fmt.Errorf("failed to list versions of document %d: %w", doc, err)
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to read versions of document %d: %w", doc, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// InsertVersion starts a new version.
func (db *DB) InsertVersion(v Version) (int64, error) {
	res, err := db.sql.Exec(`INSERT INTO versions (document_id, content, hash, author, started_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?)`, v.DocumentID, v.Content, v.Hash, v.Author, v.StartedAt, v.EndedAt)
	if err != nil {
		return 0, fmt.Errorf("failed to insert version of document %d: %w", v.DocumentID, err)
	}
	return res.LastInsertId()
}

// ExtendVersion replaces the content of a version that is still being written.
func (db *DB) ExtendVersion(id int64, content, hash string, endedAt int64) error {
	_, err := db.sql.Exec(`UPDATE versions SET content = ?, hash = ?, ended_at = ? WHERE id = ?`,
		content, hash, endedAt, id)
	if err != nil {
		return fmt.Errorf("failed to extend version %d: %w", id, err)
	}
	return nil
}

// PinVersion stops a version from being extended, because something refers to it.
func (db *DB) PinVersion(id int64) error {
	if _, err := db.sql.Exec(`UPDATE versions SET pinned = 1 WHERE id = ?`, id); err != nil {
		return fmt.Errorf("failed to pin version %d: %w", id, err)
	}
	return nil
}
