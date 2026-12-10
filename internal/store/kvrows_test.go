// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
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
		got, err := s.KVRowsSince(ctx, "p", c.key, c.since)
		if err != nil || !slices.Equal(show(got), c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, show(got), err, c.want)
		}
	}
	if _, err := s.KVRowsSince(ctx, AllProjects, "c", at(8, 0)); err == nil {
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
	got, err := s.KVRowsSince(ctx, "p", "s", time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC))
	var values []string
	for _, r := range got {
		values = append(values, r.Value)
	}
	if err != nil || !slices.Equal(values, []string{"1", "2", "3"}) {
		t.Fatalf("the 09:50 row is in the window, 09:00 before it: %v %v", values, err)
	}
}
