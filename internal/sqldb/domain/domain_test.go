// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"math"
	"testing"
	"time"
)

// Dsn is a pure In -> Out table: each row is one setting of a file and the URI, or the refusal, it must give.
func TestDsn(t *testing.T) {
	const path = "/tmp/a.db"
	for _, c := range []struct {
		name string
		in   DsnIn
		want DsnOut
	}{
		{"only a path: no wait, deferred, foreign keys off", DsnIn{Path: path}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(0)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"a negative Busy is 0", DsnIn{Path: path, Busy: -time.Second}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(0)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"a Busy under a millisecond waits 1 ms", DsnIn{Path: path, Busy: time.Microsecond}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(1)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"two seconds are 2000 ms", DsnIn{Path: path, Busy: 2 * time.Second}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(2000)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"25 days are clamped to MaxInt32 ms", DsnIn{Path: path, Busy: 25 * 24 * time.Hour}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(2147483647)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"the largest Duration is clamped to MaxInt32 ms", DsnIn{Path: path, Busy: time.Duration(math.MaxInt64)}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(2147483647)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"every setting, words in any case written in SQLite's", DsnIn{Path: path, Busy: time.Second, Journal: "wal", Synchronous: "normal", TxLock: "IMMEDIATE", QueryOnly: true, ReadOnly: true, Immutable: true},
			DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(1000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(0)&_pragma=query_only(1)&_txlock=immediate&mode=ro&immutable=1"}},
		{"journal alone", DsnIn{Path: path, Journal: "DELETE"}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(0)&_pragma=journal_mode(DELETE)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"exclusive transactions", DsnIn{Path: path, TxLock: "exclusive"}, DsnOut{URI: "file:/tmp/a.db?_pragma=busy_timeout(0)&_pragma=foreign_keys(0)&_txlock=exclusive"}},
		{"a path holding ?, # and % stays a path", DsnIn{Path: "/tmp/we?ird#na%me.db"}, DsnOut{URI: "file:/tmp/we%3Fird%23na%25me.db?_pragma=busy_timeout(0)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"a space in the path is escaped", DsnIn{Path: "/tmp/a b.db"}, DsnOut{URI: "file:/tmp/a%20b.db?_pragma=busy_timeout(0)&_pragma=foreign_keys(0)&_txlock=deferred"}},
		{"a journal word that adds a parameter is refused", DsnIn{Path: path, Journal: "WAL)&_pragma=query_only(1"}, DsnOut{Err: `sqldb: journal_mode "WAL)&_pragma=query_only(1" is not one of DELETE, TRUNCATE, PERSIST, MEMORY, WAL, OFF`}},
		{"a journal word outside the list is refused", DsnIn{Path: path, Journal: "wall"}, DsnOut{Err: `sqldb: journal_mode "wall" is not one of DELETE, TRUNCATE, PERSIST, MEMORY, WAL, OFF`}},
		{"a synchronous word that adds a parameter is refused", DsnIn{Path: path, Synchronous: "NORMAL&mode=ro"}, DsnOut{Err: `sqldb: synchronous "NORMAL&mode=ro" is not one of OFF, NORMAL, FULL, EXTRA`}},
		{"a transaction mode with a fragment is refused", DsnIn{Path: path, TxLock: "immediate#"}, DsnOut{Err: `sqldb: transaction mode "immediate#" is not one of deferred, immediate, exclusive`}},
		{"journal is refused before synchronous", DsnIn{Path: path, Journal: "x", Synchronous: "y"}, DsnOut{Err: `sqldb: journal_mode "x" is not one of DELETE, TRUNCATE, PERSIST, MEMORY, WAL, OFF`}},
		{"synchronous is refused before the transaction mode", DsnIn{Path: path, Synchronous: "y", TxLock: "z"}, DsnOut{Err: `sqldb: synchronous "y" is not one of OFF, NORMAL, FULL, EXTRA`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Dsn(c.in); got != c.want {
				t.Errorf("Dsn(%+v)\n got %+v\nwant %+v", c.in, got, c.want)
			}
		})
	}
}
