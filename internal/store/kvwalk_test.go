// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// walkGraph: a -> b -> c -> a is a cycle, c -> d, e -> d, d -> x -> y (x deleted), a -> chat:1 (a pointer, not a key).
func walkGraph(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	seed(t, s, map[string]string{"fact/a": "A", "fact/b": "B", "fact/c": "C", "fact/d": "D", "fact/e": "E", "fact/x": "X", "fact/y": "Y"})
	if err := s.KVLink(ctx, "p", []Link{{S: "fact/a", P: "see_also", O: "fact/b"}, {S: "fact/b", P: "see_also", O: "fact/c"},
		{S: "fact/c", P: "see_also", O: "fact/a"}, {S: "fact/c", P: "affects", O: "fact/d"}, {S: "fact/e", P: "applies_to", O: "fact/d"},
		{S: "fact/d", P: "see_also", O: "fact/x"}, {S: "fact/x", P: "supersedes", O: "fact/y"}, {S: "fact/a", P: "decided_by", O: "chat:1"}}, nil); err != nil {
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

// walked prints each reached key as "key depth s>p>o~inverse head".
func walked(out KVWalkOut) []string {
	var got []string
	for _, r := range out.Reached {
		got = append(got, fmt.Sprintf("%s %d %s>%s>%s~%s %s", r.Key, r.Depth, r.Via.S, r.Via.P, r.Via.O, r.Via.Inverse, r.Head))
	}
	return got
}

// The cycle a -> b -> c -> a is walked once: every key at its shortest depth with the edge that first reached it, in either
// direction, named from the reached key's side; the start is never reached again; a pointer and a deleted key are neither
// returned nor walked (y stands only behind the deleted x).
func TestKVWalkMeetsEachKeyOnceAtItsShortestDepth(t *testing.T) {
	s := open(t)
	walkGraph(t, s)
	want := []string{
		"fact/b 2 fact/a>see_also>fact/b~see_also B",
		"fact/c 2 fact/c>see_also>fact/a~ C",
		"fact/d 3 fact/c>affects>fact/d~affected_by D",
		"fact/e 4 fact/e>applies_to>fact/d~ E",
	}
	for _, depth := range []int{4, 5, 10} {
		if got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: depth})); !slices.Equal(got, want) {
			t.Fatalf("depth %d:\n%q\nwant\n%q", depth, got, want)
		}
	}
	if got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: 3})); !slices.Equal(got, want[:3]) {
		t.Fatalf("depth 3 stops at d: %q", got)
	}
	for _, in := range []KVWalkIn{{Start: []string{"fact/a"}, Depth: 1}, {Depth: 5}} {
		if got := walk(t, s, in); len(got.Reached) != 0 || got.Reached == nil {
			t.Fatalf("%+v reaches nothing, an empty list: %+v", in, got)
		}
	}
	// From d the walk goes against the edges too: c and e point into d.
	if got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 2})); !slices.Equal(got, []string{"fact/c 2 fact/c>affects>fact/d~ C", "fact/e 2 fact/e>applies_to>fact/d~ E"}) {
		t.Fatalf("both directions: %q", got)
	}
}

func TestKVWalkTakesDeletedKeysOnlyWhenAsked(t *testing.T) {
	s := open(t)
	walkGraph(t, s)
	got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 3, WithDeleted: true}))
	if !slices.Contains(got, "fact/x 2 fact/d>see_also>fact/x~see_also X") || !slices.Contains(got, "fact/y 3 fact/x>supersedes>fact/y~superseded_by Y") {
		t.Fatalf("with deleted, x at its last value and y behind it: %q", got)
	}
	if got := walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 2, KeysOnly: true}); len(got.Reached) != 2 || got.Reached[0].Head != "" {
		t.Fatalf("keys only leaves the heads out: %+v", got)
	}
}

// A hub cannot flood the answer: past the cap the walk stops and says so. A level wider than one query is read in parts
// (two keys a part here) and still meets the hub once.
func TestKVWalkStopsAtTheCapAndReadsAWideLevelInParts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	set := map[string]string{"hub": "H"}
	var spokes []string
	var links []Link
	for i := range 25 {
		k := fmt.Sprintf("s/%04d", i)
		set[k], spokes = "S", append(spokes, k)
		links = append(links, Link{S: k, P: "see_also", O: "hub"})
	}
	seed(t, s, set)
	if err := s.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	if got := walk(t, s, KVWalkIn{Start: spokes, Depth: 5, batch: 2}); len(got.Reached) != 1 || got.Reached[0].Key != "hub" || got.Reached[0].Depth != 2 || got.Truncated {
		t.Fatalf("a wide start meets the hub once: %+v", got)
	}
	out := walk(t, s, KVWalkIn{Start: []string{"hub"}, Depth: 2, Cap: 10, batch: 2})
	if len(out.Reached) != 10 || !out.Truncated || out.Reached[0].Key != "s/0000" || out.Reached[9].Key != "s/0009" {
		t.Fatalf("cap 10: %q truncated=%v", walked(out), out.Truncated)
	}
	if out := walk(t, s, KVWalkIn{Start: []string{"hub"}, Depth: 2, Cap: 25, batch: 2}); len(out.Reached) != 25 || out.Truncated {
		t.Fatalf("a cap that fits all: %d truncated=%v", len(out.Reached), out.Truncated)
	}
}

// The first edge is first in (s, p, o) order over the whole level, not within the part a frontier key fell in.
func TestKVWalkTakesTheFirstEdgeOfTheWholeLevel(t *testing.T) {
	s := open(t)
	seed(t, s, map[string]string{"k/0": "0", "k/1": "1", "k/2": "2", "hub": "H"})
	if err := s.KVLink(context.Background(), "p", []Link{{S: "k/1", P: "see_also", O: "hub"}, {S: "hub", P: "affects", O: "k/2"}}, nil); err != nil {
		t.Fatal(err)
	}
	got := walked(walk(t, s, KVWalkIn{Start: []string{"k/0", "k/1", "k/2"}, Depth: 2, batch: 2}))
	if !slices.Equal(got, []string{"hub 2 hub>affects>k/2~ H"}) {
		t.Fatalf("%q", got)
	}
}

// A link object written under global/ reaches the global note, named as a read of it names it, and the walk goes on from it.
func TestKVWalkReachesAGlobalNote(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	seed(t, s, map[string]string{"fact/a": "A", "fact/h": "H", "global/fact/g": "G"})
	if err := s.KVLink(ctx, "p", []Link{{S: "fact/a", P: "see_also", O: "global/fact/g"}, {S: "global/fact/g", P: "affects", O: "fact/h"}}, nil); err != nil {
		t.Fatal(err)
	}
	got := walked(walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: 3}))
	if !slices.Equal(got, []string{"global/fact/g 2 fact/a>see_also>global/fact/g~see_also G", "fact/h 3 fact/g>affects>fact/h~affected_by H"}) {
		t.Fatalf("%q", got)
	}
}

// Objects: the pointer a walk meets is returned where it hangs (an object, no head) and never walked on; a deleted key is
// still neither returned nor walked; a pointer counts in the cap. Without Objects the walk is as it was (the tests above).
func TestKVWalkObjectsReturnsPointersNotDeletedKeys(t *testing.T) {
	s := open(t)
	walkGraph(t, s)
	objects := func(out KVWalkOut) []string {
		var got []string
		for _, r := range out.Reached {
			got = append(got, fmt.Sprintf("%s %d %v", r.Key, r.Depth, r.Object))
		}
		return got
	}
	if got := objects(walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: 3, Objects: true})); !slices.Equal(got, []string{"chat:1 2 true", "fact/b 2 false", "fact/c 2 false", "fact/d 3 false"}) {
		t.Fatalf("the pointer as an object at its depth: %q", got)
	}
	if got := objects(walk(t, s, KVWalkIn{Start: []string{"fact/d"}, Depth: 3, Objects: true})); slices.ContainsFunc(got, func(k string) bool { return k[:6] == "fact/x" || k[:6] == "fact/y" }) {
		t.Fatalf("the deleted x is no object, and y behind it is not reached: %q", got)
	}
	if out := walk(t, s, KVWalkIn{Start: []string{"fact/a"}, Depth: 2, Cap: 1, Objects: true}); len(out.Reached) != 1 || !out.Reached[0].Object || !out.Truncated {
		t.Fatalf("a pointer counts in the cap: %+v", out)
	}
}

// From a problem the walk reaches its solution first, by solved_by or by the older fixed_by (the same relation), before
// the problem's other neighbours, whatever their predicates' spelling; the rest keep the (p, o) order.
func TestKVWalkReachesAProblemsSolutionFirst(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"lesson/p": "P", "known/q": "Q", "fact/a": "A", "sit/x": "X", "rule/s": "S", "rule/t": "T"})
	if err := s.KVLink(ctx, "p", []Link{{S: "lesson/p", P: "affects", O: "fact/a"}, {S: "lesson/p", P: "problem_of", O: "sit/x"},
		{S: "lesson/p", P: "solved_by", O: "rule/s"}, {S: "known/q", P: "applies_to", O: "fact/a"}, {S: "known/q", P: "fixed_by", O: "rule/t"}}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"rule/s 2 lesson/p>solved_by>rule/s~solves S", "fact/a 2 lesson/p>affects>fact/a~affected_by A", "sit/x 2 lesson/p>problem_of>sit/x~has_problem X"}
	if got := walked(walk(t, s, KVWalkIn{Start: []string{"lesson/p"}, Depth: 2})); !slices.Equal(got, want) {
		t.Fatalf("solved_by first:\n%q\nwant\n%q", got, want)
	}
	want = []string{"rule/t 2 known/q>fixed_by>rule/t~fixes T", "fact/a 2 known/q>applies_to>fact/a~applied_by A"}
	if got := walked(walk(t, s, KVWalkIn{Start: []string{"known/q"}, Depth: 2})); !slices.Equal(got, want) {
		t.Fatalf("fixed_by first, its inverse still fixes:\n%q\nwant\n%q", got, want)
	}
}
