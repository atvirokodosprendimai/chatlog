// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

const shaKey = "526abcd0000000000000000000000000000000aa"

// live lists the keys a project reads now, its global ones included.
func live(t *testing.T, s *store.Store, project string) map[string]bool {
	t.Helper()
	got, err := s.KVRead(context.Background(), project, nil, []string{""}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, e := range got {
		m[e.Key] = true
	}
	return m
}

func TestSweepDeletesStaleNotesOlderThanTheBoundInEachProject(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"now/old": "STATE x", "rule/x": "RULE kept", "global/now/g": "STATE global"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, shaKey, map[string]string{"now/s": "STATE in a keyed project"}, nil); err != nil {
		t.Fatal(err)
	}
	real := time.Now()
	run := func(in SweepIn) SweepOut {
		t.Helper()
		in.Store = s
		if in.Project == "" {
			in.Project = store.AllProjects
		}
		out, err := Sweep(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// 13 h on, every now/ note is stale, but none is 3 days old: nothing goes
	if out := run(SweepIn{MinAge: 3 * 24 * time.Hour, Now: real.Add(13 * time.Hour)}); out.String() != "dry 0 " {
		t.Fatalf("a stale note younger than min-age is kept: %q", out.String())
	}
	if out := run(SweepIn{MinAge: 3 * 24 * time.Hour, Now: real.Add(time.Hour)}); out.N != 0 {
		t.Fatalf("a note not yet stale is kept: %+v", out)
	}
	at := real.Add(4 * 24 * time.Hour)
	if out := run(SweepIn{MinAge: 3 * 24 * time.Hour, Now: at, Dry: true}); out.String() != "dry 3 [526abcd]: 1 global: 1 p: 1" {
		t.Fatalf("dry: %q", out.String())
	}
	if m := live(t, s, "p"); !m["now/old"] || !m["now/g"] {
		t.Fatalf("a dry run deleted: %v", m)
	}
	if out := run(SweepIn{MinAge: 3 * 24 * time.Hour, Now: at}); out.String() != "swept 3 [526abcd]: 1 global: 1 p: 1" {
		t.Fatalf("sweep: %q", out.String())
	}
	if m := live(t, s, "p"); m["now/old"] || m["now/g"] || !m["rule/x"] {
		t.Fatalf("the stale notes go, the rule stays: %v", m)
	}
	if m := live(t, s, shaKey); m["now/s"] {
		t.Fatalf("the keyed project's note, written back by its short label, stays: %v", m)
	}
	if got, err := s.KVReadFull(ctx, "p", []string{"now/old"}, nil, time.Time{}, true, false); err != nil || len(got) != 1 || got[0].DeletedAt == nil {
		t.Fatalf("a sweep is a soft delete, the history stays: %+v %v", got, err)
	}
}
