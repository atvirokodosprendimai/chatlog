// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// walkGraph: a -> b -> c -> a is a cycle, c -> d, e -> d, d -> x (x deleted), a -> chat:1 (a pointer, not a key).
func walkGraph(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	seed(t, s, map[string]string{"fact/a": "A", "fact/b": "B", "fact/c": "C", "fact/d": "D", "fact/e": "E", "fact/x": "X"})
	if err := s.KVLink(ctx, "p", []Link{{S: "fact/a", P: "see_also", O: "fact/b"}, {S: "fact/b", P: "see_also", O: "fact/c"},
		{S: "fact/c", P: "see_also", O: "fact/a"}, {S: "fact/c", P: "affects", O: "fact/d"}, {S: "fact/e", P: "applies_to", O: "fact/d"},
		{S: "fact/d", P: "see_also", O: "fact/x"}, {S: "fact/a", P: "decided_by", O: "chat:1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", nil, []string{"fact/x"}); err != nil {
		t.Fatal(err)
	}
}

func walk(t *testing.T, s *Store, in KVWalkIn) KVWalkOut {
	t.Helper()
	in.Project = "p"
	out, err := s.KVWalk(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func walked(out KVWalkOut) []string {
	var got []string
	for _, r := range out.Reached {
		got = append(got, fmt.Sprintf("%s %d %s>%s>%s %s", r.Key, r.Depth, r.Via.S, r.Via.P, r.Via.O, r.Head))
	}
	return got
}

// The cycle a -> b -> c -> a is walked once: every key at its shortest depth with the edge that first reached it, in either
// direction; the start is never reached again; a pointer and a deleted key are neither returned nor walked.
func TestKVWalkMeetsEachKeyOnceAtItsShortestDepth(t *testing.T) {
	s := open(t)
	walkGraph(t, s)
	want := []string{
		"fact/b 2 fact/a>see_also>fact/b B",
		"fact/c 2 fact/c>see_also>fact/a C",
		"fact/d 3 fact/c>affects>fact/d D",
		"fact/e 4 fact/e>applies_to>fact/d E",
	}
	for _, depth := range []int{4, 5, 10} {
		if got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: depth})); !slices.Equal(got, want) {
			t.Fatalf("depth %d:\n%q\nwant\n%q", depth, got, want)
		}
	}
	if got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: 3})); !slices.Equal(got, want[:3]) {
		t.Fatalf("depth 3 stops at d: %q", got)
	}
	if got := walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: 1}); len(got.Reached) != 0 || got.Reached == nil {
		t.Fatalf("depth 1 reaches nothing, an empty list: %+v", got)
	}
	// From d the walk goes against the edges too: c and e point into d.
	if got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 2})); !slices.Equal(got, []string{"fact/c 2 fact/c>affects>fact/d C", "fact/e 2 fact/e>applies_to>fact/d E"}) {
		t.Fatalf("both directions: %q", got)
	}
}

func TestKVWalkTakesDeletedKeysOnlyWhenAsked(t *testing.T) {
	s := open(t)
	walkGraph(t, s)
	got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 2, WithDeleted: true}))
	if !slices.Contains(got, "fact/x 2 fact/d>see_also>fact/x X") {
		t.Fatalf("with deleted, x at its last value: %q", got)
	}
	if got := walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 2, KeysOnly: true}); len(got.Reached) != 2 || got.Reached[0].Head != "" {
		t.Fatalf("keys only leaves the heads out: %+v", got)
	}
}

// A hub cannot flood the answer: past the cap the walk stops and says so. A wide level (more keys than one query takes)
// is read in parts and still meets the hub once.
func TestKVWalkStopsAtTheCapAndReadsAWideLevelInParts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	set := map[string]string{"hub": "H"}
	var spokes []string
	var links []Link
	for i := range kvWalkBatch + 50 {
		k := fmt.Sprintf("s/%04d", i)
		set[k], spokes = "S", append(spokes, k)
		links = append(links, Link{S: k, P: "see_also", O: "hub"})
	}
	seed(t, s, set)
	if err := s.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	if got := walk(t, s, KVWalkIn{Start: spokes, Depth: 5}); len(got.Reached) != 1 || got.Reached[0].Key != "hub" || got.Reached[0].Depth != 2 || got.Truncated {
		t.Fatalf("a wide start meets the hub once: %+v", got)
	}
	out := walk(t, s, KVWalkIn{Start: []string{"hub"}, Depth: 2, Cap: 10})
	if len(out.Reached) != 10 || !out.Truncated || out.Reached[0].Key != "s/0000" {
		t.Fatalf("cap 10: %d truncated=%v", len(out.Reached), out.Truncated)
	}
	if out := walk(t, s, KVWalkIn{Start: []string{"hub"}, Depth: 2, Cap: kvWalkBatch + 50}); len(out.Reached) != kvWalkBatch+50 || out.Truncated {
		t.Fatalf("a cap that fits all: %d truncated=%v", len(out.Reached), out.Truncated)
	}
}
