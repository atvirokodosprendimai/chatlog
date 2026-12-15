// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package sqldb is the one place chatlog opens SQLite. Every pool, the store's two, the read-only views of another
// memory's file and of a Hermes state.db, and the files tests write, comes from Open, so every connection is made the
// same way: through github.com/ncruces/go-sqlite3 (SQLite built to wasm and translated to Go, no cgo), with FTS5 and
// vec1 registered on it.
//
// Intent: one function, one input struct, one *sql.DB out. A caller says what it wants of the file (how long to wait
// for a lock, journal, synchronous, how transactions begin, read-only); Open turns that into the driver's file: URI.
//
// PROMISE, after Open returns a nil error:
//   - every connection the pool opens, the first and any later one, knows the fts5 and vec1 modules: they are
//     registered per connection by the driver's open callback, never through process-wide state;
//   - each connection waits busy_timeout(Busy) for a lock, Busy 0 (or below) included as 0: no wait, as modernc had;
//     a positive Busy under 1 ms waits 1 ms, one past SQLite's int (about 24.8 days) math.MaxInt32 ms; the driver's
//     own default of one minute never applies;
//   - foreign key enforcement is off, as it was under modernc (this SQLite build turns it on by default);
//   - a transaction begins deferred unless TxLock names another mode (the driver's own default is immediate);
//   - journal_mode and synchronous are set only when named; query_only, mode=ro and immutable=1 only when asked.
//
// Open does not touch the file: the first connection is made at the first statement or Ping, so a missing or broken
// file is said there, not here. An error from Open is a setting it refused: a Journal, Synchronous or TxLock word that is
// not one of SQLite's own (it would otherwise go into the URI, where '&' or ')' adds a parameter), or a DSN the driver
// refused.
//
// The code in plain words:
//  0. Journal, Synchronous and TxLock are each looked up, case aside, in SQLite's own list of words for them; one
//     outside its list is an error naming it; the word found is written in the list's case.
//  1. The path becomes a file: URI through net/url, so a path holding '?', '#' or '%' stays a path.
//  2. busy_timeout comes first (the driver's doc: busy timeout and locking mode are set first), in milliseconds,
//     a negative Busy clamped to 0, a positive one to between 1 and math.MaxInt32.
//  3. journal_mode and synchronous follow when not empty, then foreign_keys(0), then query_only(1) when asked.
//  4. _txlock is always written: TxLock, or deferred when it is empty.
//  5. mode=ro and immutable=1 when asked.
//  6. driver.Open gets the URI and a callback that registers fts5, then vec1, on each new connection; a failed
//     registration fails that connection, with the module named.
package sqldb

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/sqldb/domain"
	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
	"github.com/ncruces/go-sqlite3/ext/vec1"
)

// DriverName is the name the ncruces driver package registers with database/sql.
const DriverName = "sqlite3"

// OpenIn is what a caller wants of the file. The zero value but Path is a read-write pool that waits for no lock and
// begins deferred transactions.
type OpenIn struct {
	Path        string        // the file; it becomes a file: URI
	Busy        time.Duration // busy_timeout, always written; below zero is 0, else 1 ms to math.MaxInt32 ms
	Journal     string        // "" leaves journal_mode alone; "WAL", "DELETE"
	Synchronous string        // "" leaves synchronous alone; "NORMAL"
	TxLock      string        // "" is "deferred"; "immediate" makes BEGIN take the write lock
	QueryOnly   bool          // query_only(1): no statement of this pool writes
	ReadOnly    bool          // mode=ro
	Immutable   bool          // immutable=1: the file never changes while open, no lock and no journal beside it
}

// Open opens a pool on in.Path whose every connection has FTS5 and vec1 and the settings in.
func Open(in OpenIn) (*sql.DB, error) {
	out := domain.Dsn(domain.DsnIn{
		Path: in.Path, Busy: in.Busy, Journal: in.Journal, Synchronous: in.Synchronous, TxLock: in.TxLock,
		QueryOnly: in.QueryOnly, ReadOnly: in.ReadOnly, Immutable: in.Immutable,
	})
	if out.Err != "" {
		return nil, errors.New(out.Err)
	}
	return driver.Open(out.URI, extensions)
}

// extensions registers fts5, then vec1, on one new connection.
func extensions(c *sqlite3.Conn) error {
	if err := fts5.Register(c); err != nil {
		return fmt.Errorf("fts5: %w", err)
	}
	if err := vec1.Register(c); err != nil {
		return fmt.Errorf("vec1: %w", err)
	}
	return nil
}
