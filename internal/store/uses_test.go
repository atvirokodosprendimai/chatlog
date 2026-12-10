// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// Three projects by whole sha, each with an alias; B's own note `uses` names A. uses_words.md says why the reach is
// asked for with WithUses.
var (
	usesKeyA = "aaaa111" + strings.Repeat("0", 33)
	usesKeyB = "bbbb222" + strings.Repeat("0", 33)
	usesKeyC = "cccc333" + strings.Repeat("0", 33)
)

func usesFixture(t *testing.T) (context.Context, *Store) {
	t.Helper()
	ctx, s := context.Background(), open(t)
	for alias, key := range map[string]string{"A": usesKeyA, "B": usesKeyB, "C": usesKeyC} {
		if err := s.AddAlias(ctx, key, alias); err != nil {
			t.Fatal(err)
		}
	}
	for p, set := range map[string]map[string]string{
		"A": {"rule/a": "quokka rule of A"},
		"C": {"rule/c": "quokka rule of C"},
		"B": {"rule/b": "quokka rule of B"},
	} {
		if _, err := s.KVWrite(ctx, p, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, s
}

func usesWrite(t *testing.T, s *Store, project string, set map[string]string) {
	t.Helper()
	if _, err := s.KVWrite(context.Background(), project, set, nil); err != nil {
		t.Fatal(err)
	}
}

func usesRead(t *testing.T, ctx context.Context, s *Store, project string, prefixes ...string) string {
	t.Helper()
	got, err := s.KVRead(ctx, project, nil, prefixes, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range got {
		out = append(out, e.Key+"@"+e.Project)
	}
	return strings.Join(out, " ")
}

func TestUsesReadsTheNamedProjectsNotesMarkedAndOneWayOnly(t *testing.T) {
	ctx, s := usesFixture(t)
	before := usesRead(t, WithUses(ctx), s, "B", "rule/")
	if before != "rule/b@[bbbb222]" {
		t.Fatalf("B with no uses note reads as before: %s", before)
	}
	usesWrite(t, s, "B", map[string]string{"global/uses": "C"})
	if got := usesRead(t, WithUses(ctx), s, "B", "rule/"); got != before {
		t.Fatalf("a global uses note is not B's: %s", got)
	}
	usesWrite(t, s, "B", map[string]string{"uses": "A"})
	uctx := WithUses(ctx)
	if got := usesRead(t, uctx, s, "B", "rule/"); got != "rule/a@[aaaa111] rule/b@[bbbb222]" {
		t.Fatalf("B uses A: KVRead rule/: %s", got)
	}
	if got := usesRead(t, ctx, s, "B", "rule/"); got != before {
		t.Fatalf("a read that does not ask for uses reads as before: %s", got)
	}
	if got := usesRead(t, uctx, s, "B", GlobalPrefix); strings.Contains(got, "rule/a") {
		t.Fatalf("a global/ read reads no uses project: %s", got)
	}
	if got := usesRead(t, uctx, s, "A", "rule/"); got != "rule/a@[aaaa111]" {
		t.Fatalf("one direction: A reads nothing of B: %s", got)
	}
	usesWrite(t, s, "A", map[string]string{"uses": "C"})
	if got := usesRead(t, uctx, s, "B", "rule/"); got != "rule/a@[aaaa111] rule/b@[bbbb222]" {
		t.Fatalf("not transitive: B uses A, A uses C, B reads no C: %s", got)
	}
	if u, err := s.Uses(ctx, UsesIn{Project: "B"}); err != nil || !slices.Equal(u.Labels, []string{"A"}) {
		t.Fatalf("Uses of B: %+v %v", u, err)
	}
	// by words (the hook rag) and by rid (kv_search): A's note is found, C's is not
	found, err := s.KVFind(uctx, KVFindIn{Project: "B", Query: "quokka"})
	if err != nil {
		t.Fatal(err)
	}
	var fk []string
	for _, f := range found {
		fk = append(fk, f.Key+"@"+f.Project)
	}
	slices.Sort(fk)
	if strings.Join(fk, " ") != "rule/a@[aaaa111] rule/b@[bbbb222]" {
		t.Fatalf("KVFind from B: %v", fk)
	}
	pend, err := s.KVPending(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	var rids []int64
	for _, p := range pend {
		rids = append(rids, p.ID)
	}
	live, err := s.KVLatest(uctx, "B", rids, "rule/")
	if err != nil {
		t.Fatal(err)
	}
	var lk []string
	for _, e := range live {
		lk = append(lk, e.Key+"@"+e.Project)
	}
	slices.Sort(lk)
	if strings.Join(lk, " ") != "rule/a@[aaaa111] rule/b@[bbbb222]" {
		t.Fatalf("KVLatest from B: %v", lk)
	}
	// a write from B of A's key lands in B; A's note is unchanged, and B reads both
	usesWrite(t, s, "B", map[string]string{"rule/a": "B's own rule/a"})
	if got := usesRead(t, uctx, s, "A", "rule/a"); got != "rule/a@[aaaa111]" {
		t.Fatalf("A after B's write: %s", got)
	}
	a, err := s.KVRead(ctx, "A", []string{"rule/a"}, nil, time.Time{})
	if err != nil || len(a) != 1 || a[0].Value != "quokka rule of A" {
		t.Fatalf("A's note: %+v %v", a, err)
	}
	if got := usesRead(t, uctx, s, "B", "rule/a"); got != "rule/a@[aaaa111] rule/a@[bbbb222]" {
		t.Fatalf("B's own and A's rule/a, both: %s", got)
	}
}

// A global note of a key A also holds stays visible to B: a uses row never hides the global one, nor B's own.
func TestUsesNeverHidesTheGlobalNoteOfTheSameKey(t *testing.T) {
	ctx, s := usesFixture(t)
	usesWrite(t, s, "B", map[string]string{"uses": "A", "global/rule/a": "global rule/a"})
	if got := usesRead(t, WithUses(ctx), s, "B", "rule/a"); got != "rule/a@[aaaa111] rule/a@global" {
		t.Fatalf("%s", got)
	}
}

// The note's names: aliases, short shas in brackets or not, separated by commas or spaces; itself, *, global, an unknown
// word and a repeat are skipped.
func TestUsesNamesAreResolvedAndTheUnknownSkipped(t *testing.T) {
	ctx, s := usesFixture(t)
	usesWrite(t, s, "B", map[string]string{"uses": "[cccc333], B * global nosuchproject A, aaaa111"})
	u, err := s.Uses(ctx, UsesIn{Project: usesKeyB})
	if err != nil || !slices.Equal(u.Labels, []string{"C", "A"}) {
		t.Fatalf("%+v %v", u, err)
	}
	for _, p := range []string{AllProjects, GlobalProject} {
		if u, err := s.Uses(ctx, UsesIn{Project: p}); err != nil || len(u.Labels) != 0 {
			t.Fatalf("%s: %+v %v", p, u, err)
		}
	}
}
