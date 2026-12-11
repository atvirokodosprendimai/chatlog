// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A counter is a note whose value is a base-10 integer (docs/kv-counter.md): no type, no table of its own. An inc writes
// the new value as a new row, so the history keeps every step.

// kvInt reads a value as a counter: a base-10 64-bit integer, spaces round it allowed.
func kvInt(v string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
}

// CheckKey says whether k can be written as a kv key ("global/" first names the global notes): the one check every write
// makes, for a caller that keeps a key to write later (a hook note's inc KEY).
func CheckKey(k string) error {
	return kvKey(strings.TrimPrefix(k, GlobalPrefix))
}

// addInt adds b to a; ok is false when the sum passes 64 bits.
func addInt(a, b int64) (sum int64, ok bool) {
	sum = a + b
	return sum, !(b > 0 && sum < a || b < 0 && sum > a)
}

// kvIncTx adds each delta of inc to its key's value in the key's scope, inside tx after the conditions passed: an absent
// or deleted key counts from 0. Every key that cannot be counted is named; then the whole write is refused (the caller's
// tx rolls back). Each new value lands as a new row, in res.Counters and in res.Changed.
func (s *Store) kvIncTx(ctx context.Context, tx *sql.Tx, project string, inc map[string]int64, now string, res *KVWriteResult) error {
	if len(inc) == 0 {
		return nil
	}
	res.Counters = map[string]int64{}
	var fails []string
	for _, k := range slices.Sorted(maps.Keys(inc)) {
		d := inc[k]
		verb := "inc"
		if d < 0 {
			verb = "dec"
		}
		r, err := s.heldIn(ctx, tx, project, k)
		if err != nil {
			return err
		}
		var old int64
		if r.live {
			if old, err = kvInt(r.value); err != nil {
				fails = append(fails, fmt.Sprintf("%s %q: value %q is not a number, %s", verb, k, r.value, r.by("written")))
				continue
			}
		}
		n, ok := addInt(old, d)
		if !ok {
			fails = append(fails, fmt.Sprintf("%s %q: %d %+d is past 64 bits", verb, k, old, d))
			continue
		}
		col, stored := scoped(project, k)
		body, err := liveBody(ctx, tx, col, stored)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO kv(key, value, time, deleted, project, body) VALUES(?,?,?,0,?,?)`, stored, strconv.FormatInt(n, 10), now, col, body); err != nil {
			return err
		}
		res.Counters[k] = n
		res.Changed = append(res.Changed, KVChanged{Key: k, Stored: stored, Global: col == ""})
	}
	if len(fails) > 0 {
		return refuse("%s; nothing written", strings.Join(fails, "; "))
	}
	return nil
}

// KVSumLevels is how many levels one prefix's sum names at most; past it the deepest are cut first.
const KVSumLevels = 500

// KVSumIn names what KVSum adds up: Paths in Project's notes, as they stood at At (zero: now). A path that is "" or ends
// in "/" is a prefix, any other one key.
type KVSumIn struct {
	Project string
	Paths   []string
	At      time.Time
}

// KVSumOut is a sum per path asked for.
type KVSumOut struct {
	Sums map[string]KVSumOf `json:"sums"`
}

// KVSumOf is one path's sum: Total over Counters integer values, Skipped keys under a prefix whose value is not an
// integer, and for a prefix the sum under it and under each folder below it that holds a counter (Levels, at most
// KVSumLevels, LevelsCut the number cut).
type KVSumOf struct {
	Total     int64            `json:"total"`
	Counters  int              `json:"counters"`
	Skipped   int              `json:"skipped"`
	Levels    map[string]int64 `json:"levels,omitempty"`
	LevelsCut int              `json:"levels_cut,omitempty"`
}

// KVSum adds up the counters under each path: a prefix over the keys a read of it returns (KVReadFull: the project's own
// over global, as always), a key as its own value (0 when absent or deleted; a value that is not an integer is refused).
func (s *Store) KVSum(ctx context.Context, in KVSumIn) (KVSumOut, error) {
	if len(in.Paths) == 0 {
		return KVSumOut{}, refuse("name a path to sum: a key, or a prefix ending in /")
	}
	out := KVSumOut{Sums: map[string]KVSumOf{}}
	for _, path := range in.Paths {
		if _, done := out.Sums[path]; done {
			continue
		}
		sum := s.kvSumKey
		if path == "" || strings.HasSuffix(path, "/") {
			sum = s.kvSumPrefix
		}
		of, err := sum(ctx, in, path)
		if err != nil {
			return KVSumOut{}, err
		}
		out.Sums[path] = of
	}
	return out, nil
}

// kvSumPrefix sums the integer values under a prefix, and per folder below it.
func (s *Store) kvSumPrefix(ctx context.Context, in KVSumIn, path string) (KVSumOf, error) {
	kv, err := s.KVReadFull(ctx, in.Project, nil, []string{path}, in.At, false, false)
	if err != nil {
		return KVSumOf{}, err
	}
	read, _ := strings.CutPrefix(path, GlobalPrefix) // the prefix as the returned keys carry it
	of := KVSumOf{Levels: map[string]int64{path: 0}}
	for _, e := range kv {
		n, err := kvInt(e.Value)
		if err != nil {
			of.Skipped++
			continue
		}
		of.Counters++
		var ok bool
		if of.Total, ok = addInt(of.Total, n); !ok {
			return KVSumOf{}, refuse("sum %q: past 64 bits", path)
		}
		rest := strings.TrimPrefix(e.Key, read)
		for _, l := range kvLevels(path, rest) {
			if of.Levels[l], ok = addInt(of.Levels[l], n); !ok {
				return KVSumOf{}, refuse("sum %q: %q past 64 bits", path, l)
			}
		}
	}
	of.LevelsCut = cutLevels(of.Levels, KVSumLevels)
	return of, nil
}

// kvLevels is the prefix and every folder of rest below it, each ending in "/".
func kvLevels(prefix, rest string) []string {
	out := []string{prefix}
	for i := range len(rest) {
		if rest[i] == '/' {
			out = append(out, prefix+rest[:i+1])
		}
	}
	return out
}

// cutLevels deletes the deepest levels (the most "/"; among equals, the last by name) until at most max remain, and
// returns how many it deleted.
func cutLevels(levels map[string]int64, limit int) int {
	n := len(levels) - limit
	if n <= 0 {
		return 0
	}
	names := slices.Collect(maps.Keys(levels))
	slices.SortFunc(names, func(a, b string) int {
		if d := strings.Count(b, "/") - strings.Count(a, "/"); d != 0 {
			return d
		}
		return strings.Compare(b, a)
	})
	for _, k := range names[:n] {
		delete(levels, k)
	}
	return n
}

// kvSumKey is one key's value as a counter: 0 when absent or deleted. Several rows only for every project ("*"): summed.
func (s *Store) kvSumKey(ctx context.Context, in KVSumIn, path string) (KVSumOf, error) {
	kv, err := s.KVReadFull(ctx, in.Project, []string{path}, nil, in.At, false, false)
	if err != nil {
		return KVSumOf{}, err
	}
	var of KVSumOf
	for _, e := range kv {
		n, err := kvInt(e.Value)
		if err != nil {
			return KVSumOf{}, refuse("get %q: value %q is not a number, written %s in project %s", path, e.Value, e.Time.UTC().Format(kvStamp), e.Project)
		}
		var ok bool
		if of.Total, ok = addInt(of.Total, n); !ok {
			return KVSumOf{}, refuse("sum %q: past 64 bits", path)
		}
		of.Counters++
	}
	return of, nil
}

// KVRowsSince is one key's rows in the scope a write of it lands in (a global/ key the global notes, any other
// Project's own), in write order: from the row just before the first row stamped at or after since to the last (none
// when no row is stamped at or after since), a delete with DeletedAt set. A row written later with an older stamp (a
// clock that stepped back) is kept. At most limit+1 rows, the latest: cut says more were there, and then the first row
// returned is only the value the rest rise from. The hook notes count a counter's events over a window from them
// (internal/hookon, Windowed); no row is changed.
func (s *Store) KVRowsSince(ctx context.Context, project, key string, since time.Time, limit int) ([]KV, bool, error) {
	project, err := s.writeScope(ctx, project)
	if err != nil {
		return nil, false, err
	}
	col, stored := scoped(project, key)
	rows, err := s.r.QueryContext(ctx, `WITH f AS (SELECT min(rid) AS r FROM kv WHERE key = ? AND project = ? AND time >= ?)
		SELECT value, time, deleted FROM (SELECT rid, value, time, deleted FROM kv, f WHERE key = ? AND project = ?
		AND rid >= COALESCE((SELECT max(rid) FROM kv WHERE key = ? AND project = ? AND rid < f.r), f.r)
		ORDER BY rid DESC LIMIT ?) ORDER BY rid`,
		stored, col, since.UTC().Format(kvStamp), stored, col, stored, col, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []KV
	for rows.Next() {
		e := KV{Key: key, Project: label(col)}
		var t string
		var del int
		if err := rows.Scan(&e.Value, &t, &del); err != nil {
			return nil, false, err
		}
		if e.Time, err = time.Parse(kvStamp, t); err != nil { // a zero time would read as older than any window: refused, not guessed
			return nil, false, fmt.Errorf("kv %s: a row's time %q does not read: %w", key, t, err)
		}
		if del == 1 {
			at := e.Time
			e.DeletedAt = &at
		}
		out = append(out, e)
	}
	return out, len(out) > limit, rows.Err()
}
