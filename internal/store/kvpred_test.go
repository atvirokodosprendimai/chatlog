// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"testing"
	"time"
)

// uses (a project or an island node reads what another one holds) and docs (a node -> the file that documents it: a path
// in a project, the island's README.md) are predicates with their own inverse names; docs' object is a path, never walked
// into: a walk shows it as an object.
func TestKVLinkTakesUsesAndDocsWithTheirInverses(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"island/b": "B", "island/a": "A"})
	if err := s.KVLink(ctx, "p", []Link{
		{S: "island/b", P: "uses", O: "island/a"},
		{S: "island/b", P: "docs", O: "deployments/etar_lt/README.md"},
	}, nil); err != nil {
		t.Fatalf("uses and docs are predicates: %v", err)
	}
	if KVInverse["uses"] != "used_by" || KVInverse["docs"] != "docs_of" {
		t.Fatalf("inverse names: uses %q, docs %q", KVInverse["uses"], KVInverse["docs"])
	}
	w, err := s.KVWalk(ctx, KVWalkIn{Project: "p", Start: []string{"island/b"}, Depth: 3, Objects: true})
	if err != nil {
		t.Fatal(err)
	}
	var sawA, sawDoc bool
	for _, r := range w.Reached {
		switch r.Key {
		case "island/a":
			sawA = r.Via.P == "uses" && r.Depth == 2
		case "deployments/etar_lt/README.md":
			sawDoc = r.Object && r.Via.P == "docs"
		}
	}
	if !sawA || !sawDoc {
		t.Fatalf("follow walks uses to island/a and shows the docs path as an object: %+v", w.Reached)
	}
	_, in, err := s.KVEdges(ctx, "p", []string{"island/a"}, time.Time{})
	if err != nil || len(in["island/a"]) != 1 || in["island/a"][0].P != "uses" {
		t.Fatalf("island/a is used by island/b: %+v %v", in, err)
	}
}

// A docs object is a file path, never a note: even when a key of that name exists, a walk shows it as an object (no head)
// and never walks into it; without objects it is not reached at all.
func TestKVWalkNeverReadsADocsObjectAsAKey(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"island/b": "B", "alpha/README.md": "a note that happens to share the path", "rule/r": "R"})
	if err := s.KVLink(ctx, "p", []Link{
		{S: "island/b", P: "docs", O: "alpha/README.md"},
		{S: "alpha/README.md", P: "see_also", O: "rule/r"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	w, err := s.KVWalk(ctx, KVWalkIn{Project: "p", Start: []string{"island/b"}, Depth: 4, Objects: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Reached) != 1 || w.Reached[0].Key != "alpha/README.md" || !w.Reached[0].Object || w.Reached[0].Head != "" {
		t.Fatalf("the docs path is an object, not walked into (rule/r not reached): %+v", w.Reached)
	}
	w, err = s.KVWalk(ctx, KVWalkIn{Project: "p", Start: []string{"island/b"}, Depth: 4})
	if err != nil || len(w.Reached) != 0 {
		t.Fatalf("without objects nothing is reached: %+v %v", w.Reached, err)
	}
}
