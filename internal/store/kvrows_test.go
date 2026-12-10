// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// KVRowsSince: one key's rows in the scope its write lands in, the last before since and every one after, in write
// order; rows of another scope or another key are not in it. The rows are stamped by hand: no wall clock.
func TestKVRowsSinceGivesTheLastRowBeforeAndEveryRowAfter(t *testing.T) {
	ctx, s := context.Background(), open(t)
	p, err := s.ResolveProject(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, time.UTC) }
	for _, r := range []struct {
		key, value, project string
		time                time.Time
		del                 int
	}{
		{"c", "1", p, at(9, 0), 0}, {"c", "2", p, at(9, 40), 0}, {"c", "100", "", at(9, 50), 0}, {"d", "5", p, at(9, 55), 0},
		{"c", "", p, at(10, 0), 1}, {"c", "1", p, at(10, 10), 0},
	} {
		if _, err := s.w.Exec(`INSERT INTO kv(key, value, time, deleted, project) VALUES(?, ?, ?, ?, ?)`, r.key, r.value, r.time.Format(kvStamp), r.del, r.project); err != nil {
			t.Fatal(err)
		}
	}
	show := func(rows []KV) []string {
		var out []string
		for _, r := range rows {
			v := r.Value
			if r.DeletedAt != nil {
				v = "deleted"
			}
			out = append(out, r.Time.Format("15:04")+" "+v)
		}
		return out
	}
	for _, c := range []struct {
		name, key string
		since     time.Time
		want      []string
	}{
		{"the last row before since, then every row after", "c", at(9, 30), []string{"09:00 1", "09:40 2", "10:00 deleted", "10:10 1"}},
		{"a row stamped at since is after it", "c", at(9, 40), []string{"09:00 1", "09:40 2", "10:00 deleted", "10:10 1"}},
		{"since past a row: that row is the one before", "c", at(9, 41), []string{"09:40 2", "10:00 deleted", "10:10 1"}},
		{"before every row: all of them", "c", at(8, 0), []string{"09:00 1", "09:40 2", "10:00 deleted", "10:10 1"}},
		{"a global/ key reads the global notes only", "global/c", at(8, 0), []string{"09:50 100"}},
		{"another key", "d", at(9, 0), []string{"09:55 5"}},
		{"no row stamped at or after since: none", "c", at(10, 11), nil},
		{"an absent key", "e", at(8, 0), nil},
	} {
		got, _, err := s.KVRowsSince(ctx, "p", c.key, c.since, 100)
		if err != nil || !slices.Equal(show(got), c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, show(got), err, c.want)
		}
	}
	if _, _, err := s.KVRowsSince(ctx, AllProjects, "c", at(8, 0), 100); err == nil {
		t.Errorf("every project (*) is no scope a counter is written in: refused")
	}
}

// A clock that stepped back (a row stamped 09:20 written after one stamped 09:50) does not hide the rows of the window
// written before it: the rows start at the one before the first row stamped at or after since (Sonnet review
// 2026-12-10: the last row stamped before since dropped the 09:50 row).
func TestKVRowsSinceAfterAClockStepBackKeepsTheWindowRows(t *testing.T) {
	ctx, s := context.Background(), open(t)
	p, err := s.ResolveProject(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	at := func(h, m int) string { return time.Date(2026, 12, 10, h, m, 0, 0, time.UTC).Format(kvStamp) }
	for _, r := range []struct{ value, time string }{{"1", at(9, 0)}, {"2", at(9, 50)}, {"3", at(9, 20)}} {
		if _, err := s.w.Exec(`INSERT INTO kv(key, value, time, deleted, project) VALUES('s', ?, ?, 0, ?)`, r.value, r.time, p); err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := s.KVRowsSince(ctx, "p", "s", time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC), 100)
	var values []string
	for _, r := range got {
		values = append(values, r.Value)
	}
	if err != nil || !slices.Equal(values, []string{"1", "2", "3"}) {
		t.Fatalf("the 09:50 row is in the window, 09:00 before it: %v %v", values, err)
	}
}

// A hot key's window is read in at most limit+1 rows, the latest: a 720h window of a key moved on every call reads a
// bounded number of rows (Sonnet review 2026-12-10). Cut, the first row returned is the value the rest rise from.
func TestKVRowsSinceReadsAtMostLimitRows(t *testing.T) {
	ctx, s := context.Background(), open(t)
	p, err := s.ResolveProject(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	for m := 1; m <= 5; m++ {
		stamp := time.Date(2026, 12, 10, 9, 10*m, 0, 0, time.UTC).Format(kvStamp)
		if _, err := s.w.Exec(`INSERT INTO kv(key, value, time, deleted, project) VALUES('h', ?, ?, 0, ?)`, fmt.Sprint(m), stamp, p); err != nil {
			t.Fatal(err)
		}
	}
	since := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		limit int
		want  []string
		cut   bool
	}{{2, []string{"3", "4", "5"}, true}, {4, []string{"1", "2", "3", "4", "5"}, true}, {5, []string{"1", "2", "3", "4", "5"}, false}} {
		got, cut, err := s.KVRowsSince(ctx, "p", "h", since, c.limit)
		var values []string
		for _, r := range got {
			values = append(values, r.Value)
		}
		if err != nil || cut != c.cut || !slices.Equal(values, c.want) {
			t.Errorf("limit %d: %v cut %v %v, want %v cut %v", c.limit, values, cut, err, c.want, c.cut)
		}
	}
}

// A row whose time does not read is a refusal naming it, never the zero time: Windowed would read a zero time as older
// than any window and leave an event of the window uncounted, with nothing logged (rv-correctness, 2026-12-10).
func TestKVRowsSinceRefusesARowTimeThatDoesNotRead(t *testing.T) {
	ctx, s := context.Background(), open(t)
	p, err := s.ResolveProject(ctx, "p")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.Exec(`INSERT INTO kv(key, value, time, deleted, project) VALUES('f', '1', 'zz', 0, ?)`, p); err != nil {
		t.Fatal(err)
	}
	if rows, _, err := s.KVRowsSince(ctx, "p", "f", time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC), 100); err == nil || !strings.Contains(err.Error(), `"zz"`) {
		t.Fatalf("rows %+v err %v, want a refusal naming the time", rows, err)
	}
}
