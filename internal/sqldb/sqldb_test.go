// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package sqldb_test

import (
	"context"
	"database/sql"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
)

// modules counts fts5 and vec1 among the modules a connection knows.
func modules(t *testing.T, c *sql.Conn) int {
	t.Helper()
	var n int
	if err := c.QueryRowContext(context.Background(), `SELECT count(*) FROM pragma_module_list WHERE name IN ('fts5', 'vec1')`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Every connection the pool opens, not only the first, has FTS5 and vec1: three held at once are three connections.
func TestEveryConnectionOfAPoolHasFTS5AndVec1(t *testing.T) {
	ctx := context.Background()
	db, err := sqldb.Open(sqldb.OpenIn{Path: filepath.Join(t.TempDir(), "a.db"), Journal: "WAL"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(3)
	var conns []*sql.Conn
	for range 3 {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for i, c := range conns {
		if n := modules(t, c); n != 2 {
			t.Errorf("connection %d knows %d of fts5 and vec1, want 2", i, n)
		}
		if _, err := c.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS f USING fts5(x, tokenize='unicode61 remove_diacritics 2')`); err != nil {
			t.Errorf("connection %d: fts5: %v", i, err)
		}
		var d float64
		if err := c.QueryRowContext(ctx, `SELECT vec1_cos_distance(vec1_from_json('[1,0]'), vec1_from_json('[0,1]'))`).Scan(&d); err != nil || d < 0.99 || d > 1.01 {
			t.Errorf("connection %d: vec1_cos_distance of two orthogonal vectors = %v %v, want 1", i, d, err)
		}
		c.Close()
	}
}

// The same driver opened past sqldb.Open has neither: what Open adds to each connection is what puts them there.
func TestAConnectionOpenedWithoutTheExtensionsHasNeither(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open(sqldb.DriverName, "file:"+filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if n := modules(t, c); n != 0 {
		t.Fatalf("a bare connection knows %d of fts5 and vec1, want 0", n)
	}
	if _, err := c.ExecContext(ctx, `CREATE VIRTUAL TABLE f USING fts5(x)`); err == nil || !strings.Contains(err.Error(), "no such module: fts5") {
		t.Fatalf("fts5 on a bare connection: %v, want no such module", err)
	}
}

// One place opens SQLite: no other non-test Go file of the module calls sql.Open or sql.OpenDB or imports a driver or
// the bare driver package, so no connection is made without the extensions. Only internal/sqldb itself is exempt, by
// its path: another directory named sqldb is read like any other.
func TestOnlySqldbOpensSQLite(t *testing.T) {
	root := filepath.Join("..", "..")
	exempt := filepath.Join(root, "internal", "sqldb")
	var bad []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || filepath.Dir(p) == exempt {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, s := range []string{"sql.Open(", "sql.OpenDB(", `"modernc.org/sqlite"`, `"github.com/ncruces/go-sqlite3"`, `"github.com/ncruces/go-sqlite3/driver"`} {
			if strings.Contains(string(b), s) {
				bad = append(bad, p+": "+s)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Fatalf("SQLite opened outside internal/sqldb:\n%s", strings.Join(bad, "\n"))
	}
}

// A word that is not one of SQLite's own for journal_mode, synchronous or the transaction mode is refused by Open: it
// never reaches the URI, where '&' or ')' would add a parameter of its own.
func TestOpenRefusesAWordOutsideSQLitesLists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	for _, in := range []sqldb.OpenIn{
		{Path: path, Journal: "WAL)&_pragma=query_only(1"},
		{Path: path, Synchronous: "NORMAL&mode=ro"},
		{Path: path, TxLock: "immediate#"},
		{Path: path, Journal: "wall"},
	} {
		if db, err := sqldb.Open(in); err == nil {
			db.Close()
			t.Errorf("%+v opened, want refused", in)
		}
	}
	for _, in := range []sqldb.OpenIn{{Path: path, Journal: "wal", Synchronous: "normal", TxLock: "IMMEDIATE"}, {Path: path, Journal: "DELETE"}} {
		db, err := sqldb.Open(in)
		if err != nil {
			t.Fatalf("%+v: %v", in, err)
		}
		if err := db.Ping(); err != nil {
			t.Fatalf("%+v ping: %v", in, err)
		}
		db.Close()
	}
}

// busy_timeout as a connection reads it back: a positive Busy under a millisecond waits 1 ms, not 0; a Busy past
// SQLite's int (about 24.8 days in milliseconds) is clamped to math.MaxInt32 ms, not wrapped or read as 0.
func TestBusyIsClampedToSQLitesRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.db")
	for _, c := range []struct {
		busy time.Duration
		want int64
	}{
		{-time.Second, 0},
		{0, 0},
		{time.Microsecond, 1},
		{2 * time.Second, 2000},
		{25 * 24 * time.Hour, math.MaxInt32},
		{time.Duration(math.MaxInt64), math.MaxInt32},
	} {
		db, err := sqldb.Open(sqldb.OpenIn{Path: path, Busy: c.busy})
		if err != nil {
			t.Fatal(err)
		}
		var got int64
		err = db.QueryRow(`PRAGMA busy_timeout`).Scan(&got)
		db.Close()
		if err != nil || got != c.want {
			t.Errorf("Busy %v: busy_timeout %d %v, want %d", c.busy, got, err, c.want)
		}
	}
}
