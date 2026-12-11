// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hermestest builds a fake Hermes state.db from Hermes's own schema (schema.sql, no data) for tests: it is the
// writer Hermes would be, beside chatlog's read-only reader.
package hermestest

import (
	"database/sql"
	_ "embed"
	"os"
	"path/filepath"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
)

//go:embed schema.sql
var schema string

// DB is the fake Hermes: one writer connection to the file.
type DB struct {
	*sql.DB
	t *testing.T
}

// New creates path with Hermes's schema in journal mode (WAL as Hermes runs it, or DELETE for a lock test).
func New(t *testing.T, path, journal string) *DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sqldb.Open(sqldb.OpenIn{Path: path, Journal: journal})
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("hermes schema: %v", err)
	}
	return &DB{DB: db, t: t}
}

// Session adds a session row; cwd may be empty.
func (d *DB) Session(id, cwd string, started float64) {
	d.t.Helper()
	if _, err := d.Exec(`INSERT INTO sessions(id, source, cwd, started_at) VALUES(?, 'cli', ?, ?)`, id, cwd, started); err != nil {
		d.t.Fatal(err)
	}
}

// End marks a session ended.
func (d *DB) End(id string, at float64) {
	d.t.Helper()
	if _, err := d.Exec(`UPDATE sessions SET ended_at = ? WHERE id = ?`, at, id); err != nil {
		d.t.Fatal(err)
	}
}

// Msg is one message to add; zero fields are NULL or their defaults.
type Msg struct {
	Session, Role, Content, ToolCallID, ToolCalls string
	Time                                          float64
	Inactive                                      bool // active = 0, compacted = 0: rewound away
}

// Add appends a message and returns its id.
func (d *DB) Add(m Msg) int64 {
	d.t.Helper()
	active := 1
	if m.Inactive {
		active = 0
	}
	res, err := d.Exec(`INSERT INTO messages(session_id, role, content, tool_call_id, tool_calls, timestamp, active) VALUES(?,?,?,nullif(?, ''),nullif(?, ''),?,?)`,
		m.Session, m.Role, m.Content, m.ToolCallID, m.ToolCalls, m.Time, active)
	if err != nil {
		d.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}
