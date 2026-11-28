// Package store is the SQLite persistence for history, threads and CRDT state.
package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// DB is the database. Only the server process opens it.
type DB struct {
	sql *sql.DB
}

/*
Open opens or creates the database and brings its schema up to date.

There is one connection: the server is the only writer and serialises its own
work, so a pool would only add lock contention. WAL with synchronous=NORMAL
survives the process being killed, which is the failure this has to survive.
*/
func Open(path string) (*DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)" +
		"&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	conn.SetMaxOpenConns(1)
	db := &DB{sql: conn}
	if err := db.migrate(); err != nil {
		conn.Close()
		return nil, err
	}
	return db, nil
}

// Close closes the database.
func (db *DB) Close() error {
	return db.sql.Close()
}

// Now is the timestamp format used throughout: Unix milliseconds.
func Now() int64 {
	return time.Now().UnixMilli()
}
