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

// staleNow makes now/ the stale prefix of the store's roles (none goes old by default), so its notes go old after 12h.
func staleNow(t *testing.T, s *store.Store) {
	t.Helper()
	if _, err := s.KVWrite(context.Background(), store.GlobalProject, map[string]string{"system/stale": "now/"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSweepDeletesStaleNotesOlderThanTheBoundInEachProject(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	staleNow(t, s)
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

func TestSweepSkipsTheKeysAWriteWouldHoldAndCountsThem(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	staleNow(t, s)
	if _, err := s.KVWritePlan(ctx, store.KVPlan{Project: "p", Set: map[string]string{
		"now/a": "stale parent", "now/a/keep": "a live child, not stale",
		"now/b": "stale parent", "now/b/c": "stale child",
		"lock/now/l": "append", "now/l/x": "stale, under p's lock",
		"lock/now/m/x": "append", "now/m": "stale, its stale child is held", "now/m/x": "stale, under p's lock",
	}, Expires: map[string]string{"now/a/keep": "36500d"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "q", map[string]string{"lock/now": "append", "now/q": "stale, under q's lock"}, nil); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC) // past every note's staleness, before now/a/keep expires
	in := SweepIn{Store: s, Project: store.AllProjects, MinAge: time.Hour, Now: at, Dry: true}
	out, err := Sweep(ctx, in)
	if err != nil || out.String() != "dry 2 p: 2 skipped 5 held (a lock or live children)" {
		t.Fatalf("dry: %q %v", out.String(), err)
	}
	in.Dry = false
	out, err = Sweep(ctx, in)
	if err != nil || out.String() != "swept 2 p: 2 skipped 5 held (a lock or live children)" || out.Skipped != 5 || out.N != 2 {
		t.Fatalf("sweep: %q %+v %v", out.String(), out, err)
	}
	m := live(t, s, "p")
	for _, k := range []string{"now/a", "now/a/keep", "now/l/x", "now/m", "now/m/x"} {
		if !m[k] {
			t.Fatalf("a held key stays, %s: %v", k, m)
		}
	}
	if m["now/b"] || m["now/b/c"] {
		t.Fatalf("a stale parent and its stale child go together: %v", m)
	}
	if m := live(t, s, "q"); !m["now/q"] {
		t.Fatalf("a project whose every stale key is held writes nothing: %v", m)
	}
}

func TestSweepLineNamesTheSkippedOnlyWhenThereAreSome(t *testing.T) {
	one := []ProjectKeys{{Project: "p", Keys: []string{"now/a"}}}
	for _, c := range []struct {
		out  SweepOut
		want string
	}{
		{SweepOut{N: 1, Projects: one}, "swept 1 p: 1"},
		{SweepOut{N: 1, Projects: one, Skipped: 2}, "swept 1 p: 1 skipped 2 held (a lock or live children)"},
		{SweepOut{Dry: true}, "dry 0 "},
		{SweepOut{Dry: true, Skipped: 1}, "dry 0 skipped 1 held (a lock or live children)"},
	} {
		if got := c.out.String(); got != c.want {
			t.Fatalf("got %q, want %q", got, c.want)
		}
	}
}

// A child written between the sweep's question and its write holds the parent in the write's own transaction: the
// sweep asks again, leaves the parent out and counts it, never failing on it.
func TestSweepWriteAsksAgainWhenTheWriteIsHeld(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"now/z": "stale parent", "now/y": "stale leaf"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", map[string]string{"now/z/c": "a child written after the question"}, nil); err != nil {
		t.Fatal(err)
	}
	written, skipped, err := sweepWrite(ctx, s, ProjectKeys{Project: "p", Keys: []string{"now/z", "now/y"}})
	if err != nil || len(written) != 1 || written[0] != "now/y" || skipped != 1 {
		t.Fatalf("written %v skipped %d %v", written, skipped, err)
	}
	if m := live(t, s, "p"); !m["now/z"] || m["now/y"] {
		t.Fatalf("the held parent stays, the leaf goes: %v", m)
	}
}
