package store

import "fmt"

/*
migrations are applied in order, once each. Never edit one that has shipped;
add another.
*/
var migrations = []string{
	`CREATE TABLE documents (
		id INTEGER PRIMARY KEY,
		path TEXT NOT NULL UNIQUE,
		crdt_state BLOB,
		crdt_seq INTEGER NOT NULL DEFAULT 0,
		disk_hash TEXT NOT NULL DEFAULT '',
		disk_seq INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		deleted_at INTEGER
	);
	CREATE TABLE ops (
		document_id INTEGER NOT NULL REFERENCES documents(id),
		seq INTEGER NOT NULL,
		data BLOB NOT NULL,
		PRIMARY KEY (document_id, seq)
	);
	CREATE TABLE versions (
		id INTEGER PRIMARY KEY,
		document_id INTEGER NOT NULL REFERENCES documents(id),
		content TEXT NOT NULL,
		hash TEXT NOT NULL,
		author TEXT NOT NULL,
		pinned INTEGER NOT NULL DEFAULT 0,
		started_at INTEGER NOT NULL,
		ended_at INTEGER NOT NULL
	);
	CREATE INDEX versions_by_document ON versions(document_id, id);
	CREATE TABLE threads (
		id INTEGER PRIMARY KEY,
		document_id INTEGER NOT NULL REFERENCES documents(id),
		status TEXT NOT NULL,
		created_version_id INTEGER NOT NULL REFERENCES versions(id),
		resolved_version_id INTEGER REFERENCES versions(id),
		quote TEXT NOT NULL,
		prefix TEXT NOT NULL,
		suffix TEXT NOT NULL,
		start_pos TEXT NOT NULL,
		end_pos TEXT NOT NULL,
		outdated INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		resolved_at INTEGER
	);
	CREATE INDEX threads_by_document ON threads(document_id);
	CREATE TABLE messages (
		id INTEGER PRIMARY KEY,
		thread_id INTEGER NOT NULL REFERENCES threads(id),
		author TEXT NOT NULL,
		body TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX messages_by_thread ON messages(thread_id, id);`,
}

func (db *DB) migrate() error {
	if _, err := db.sql.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return fmt.Errorf("failed to create migrations table: %w", err)
	}
	var done int
	if err := db.sql.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&done); err != nil {
		return fmt.Errorf("failed to read schema version: %w", err)
	}
	for v := done; v < len(migrations); v++ {
		if err := db.applyMigration(v + 1); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) applyMigration(version int) error {
	tx, err := db.sql.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin migration %d: %w", version, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(migrations[version-1]); err != nil {
		return fmt.Errorf("failed to apply migration %d: %w", version, err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
		return fmt.Errorf("failed to record migration %d: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit migration %d: %w", version, err)
	}
	return nil
}
