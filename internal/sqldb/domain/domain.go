// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of internal/sqldb: what a caller wants of a SQLite file goes in as one struct, the
// driver's file: URI (or the refusal of a setting) comes out as another. It touches no file, driver or clock.
//
// The URI in plain words:
//  0. Journal, Synchronous and TxLock are each looked up, case aside, in SQLite's own list of words for them; one
//     outside its list is an error naming it; the word found is written in the list's case.
//  1. The path becomes a file: URI through net/url, so a path holding '?', '#' or '%' stays a path.
//  2. busy_timeout comes first (the driver's doc: busy timeout and locking mode are set first), in milliseconds,
//     a negative Busy clamped to 0, a positive one to between 1 and math.MaxInt32.
//  3. journal_mode and synchronous follow when not empty, then foreign_keys(0), then query_only(1) when asked.
//  4. _txlock is always written: TxLock, or deferred when it is empty.
//  5. mode=ro and immutable=1 when asked.
package domain

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
)

// DsnIn is what a caller wants of the file; the fields mean what the same fields of sqldb.OpenIn mean.
type DsnIn struct {
	Path        string
	Busy        time.Duration
	Journal     string
	Synchronous string
	TxLock      string
	QueryOnly   bool
	ReadOnly    bool
	Immutable   bool
}

// DsnOut is the file: URI of the setting, or the reason a setting was refused. Err is empty when URI is set.
type DsnOut struct {
	URI string
	Err string
}

// Dsn is the file: URI of in, in the order the package doc gives; a Journal, Synchronous or TxLock word outside
// SQLite's own list is refused in Err, the first of them in that order.
func Dsn(in DsnIn) DsnOut {
	journal, err := word("journal_mode", in.Journal, []string{"DELETE", "TRUNCATE", "PERSIST", "MEMORY", "WAL", "OFF"})
	if err != "" {
		return DsnOut{Err: err}
	}
	sync, err := word("synchronous", in.Synchronous, []string{"OFF", "NORMAL", "FULL", "EXTRA"})
	if err != "" {
		return DsnOut{Err: err}
	}
	txlock, err := word("transaction mode", in.TxLock, []string{"deferred", "immediate", "exclusive"})
	if err != "" {
		return DsnOut{Err: err}
	}
	q := []string{fmt.Sprintf("_pragma=busy_timeout(%d)", busyMillis(in.Busy))}
	if journal != "" {
		q = append(q, "_pragma=journal_mode("+journal+")")
	}
	if sync != "" {
		q = append(q, "_pragma=synchronous("+sync+")")
	}
	q = append(q, "_pragma=foreign_keys(0)")
	if in.QueryOnly {
		q = append(q, "_pragma=query_only(1)")
	}
	if txlock == "" {
		txlock = "deferred"
	}
	q = append(q, "_txlock="+txlock)
	if in.ReadOnly {
		q = append(q, "mode=ro")
	}
	if in.Immutable {
		q = append(q, "immutable=1")
	}
	u := url.URL{Scheme: "file", OmitHost: true, Path: in.Path, RawQuery: strings.Join(q, "&")}
	return DsnOut{URI: u.String()}
}

// word returns v as written in words, case aside; "" stays ""; any other word is an error text naming the setting.
func word(setting, v string, words []string) (string, string) {
	if v == "" {
		return "", ""
	}
	for _, w := range words {
		if strings.EqualFold(v, w) {
			return w, ""
		}
	}
	return "", fmt.Sprintf("sqldb: %s %q is not one of %s", setting, v, strings.Join(words, ", "))
}

// busyMillis is d in milliseconds as SQLite's int busy_timeout takes it: 0 at or below zero, at least 1 above it (a
// positive wait is a wait), at most math.MaxInt32 (a larger value would not parse, leaving the driver's default).
func busyMillis(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	return min(max(d.Milliseconds(), 1), math.MaxInt32)
}
