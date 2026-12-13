// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func seed(t *testing.T, s *Store, set map[string]string) {
	t.Helper()
	if _, err := s.KVWrite(context.Background(), "p", set, nil); err != nil {
		t.Fatal(err)
	}
}

func TestKVLinkAddsAndDeletesAndKeepsTheHistory(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"waits/m/image": "WAIT M", "now/jur/api": "STATE live"})
	if err := s.KVLink(ctx, "p", []Link{
		{S: "waits/m/image", P: "blocked_by", O: "now/jur/api"},
		{S: "waits/m/image", P: "applies_to", O: "zone/z1"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	between := time.Now()
	time.Sleep(2 * time.Millisecond)
	if err := s.KVLink(ctx, "p", nil, []Link{{S: "waits/m/image", P: "applies_to", O: "zone/z1"}}); err != nil {
		t.Fatal(err)
	}
	out, in, err := s.KVEdges(ctx, "p", []string{"waits/m/image", "now/jur/api"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out["waits/m/image"]) != 1 || out["waits/m/image"][0] != (Edge{P: "blocked_by", O: "now/jur/api"}) {
		t.Fatalf("out, the deleted edge left out: %+v", out)
	}
	if len(in["now/jur/api"]) != 1 || in["now/jur/api"][0] != (Edge{S: "waits/m/image", P: "blocked_by"}) {
		t.Fatalf("in: %+v", in)
	}
	then, _, err := s.KVEdges(ctx, "p", []string{"waits/m/image"}, between)
	if err != nil || len(then["waits/m/image"]) != 2 {
		t.Fatalf("before the delete both edges stood: %+v %v", then, err)
	}
	var rows int
	s.r.QueryRowContext(ctx, `SELECT count(*) FROM kv_link`).Scan(&rows)
	if rows != 3 {
		t.Fatalf("append-only: %d rows, want 3 (two adds, one tombstone)", rows)
	}
}

func TestKVLinkRefusesTheWholeWriteOnOneBadLink(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"fact/a": "v"})
	ok := Link{S: "fact/a", P: "see_also", O: "chat:6349"}
	bad := map[string]Link{
		"a predicate not on the list": {S: "fact/a", P: "causes", O: "x"},
		"a subject that is no key":    {S: "fact/absent", P: "see_also", O: "x"},
		"an empty object":             {S: "fact/a", P: "see_also", O: ""},
		"an object with a space":      {S: "fact/a", P: "see_also", O: "a b"},
	}
	for name, l := range bad {
		if err := s.KVLink(ctx, "p", []Link{ok, l}, nil); !errors.Is(err, ErrRefused) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := s.KVLink(ctx, "p", []Link{ok}, []Link{ok}); !errors.Is(err, ErrRefused) {
		t.Fatalf("added and deleted at once: %v", err)
	}
	if err := s.KVLink(ctx, "p", nil, nil); !errors.Is(err, ErrRefused) {
		t.Fatalf("nothing to write: %v", err)
	}
	if out, _, _ := s.KVEdges(ctx, "p", []string{"fact/a"}, time.Time{}); len(out) != 0 {
		t.Fatalf("a refused write linked: %+v", out)
	}
}

// A problem points to the situation it belongs to (problem_of) and, once solved, to its solution
// (solved_by), so a recall that meets the problem again is one hop from the fix; from the problem the solution comes
// first, and each reads backwards by its own name (has_problem, solves). fixed_by stays and keeps its inverse fixes.
func TestKVLinkProblemOfAndSolvedBy(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"lesson/p": "a mistake", "rule/r": "the rule that refuses it", "sit/x": "the situation"})
	if err := s.KVLink(ctx, "p", []Link{
		{S: "lesson/p", P: "affects", O: "tool/a"},
		{S: "lesson/p", P: "problem_of", O: "sit/x"},
		{S: "lesson/p", P: "see_also", O: "known/b"},
		{S: "lesson/p", P: "solved_by", O: "rule/r"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	out, _, err := s.KVEdges(ctx, "p", []string{"lesson/p"}, time.Time{})
	if err != nil || len(out["lesson/p"]) != 4 || out["lesson/p"][0] != (Edge{P: "solved_by", O: "rule/r"}) {
		t.Fatalf("the solution first from the problem: %+v %v", out, err)
	}
	for p, inv := range map[string]string{"problem_of": "has_problem", "solved_by": "solves", "fixed_by": "fixes"} {
		if KVInverse[p] != inv {
			t.Fatalf("%s reads back as %q, want %q", p, KVInverse[p], inv)
		}
	}
	for p, rel := range map[string]string{"fixed_by": "solved_by", "solved_by": "solved_by", "problem_of": "problem_of", "affects": "affects"} {
		if KVRelation(p) != rel {
			t.Fatalf("%s is the relation %q, want %q", p, KVRelation(p), rel)
		}
	}
	// a kind not on the list is still refused, and the refusal names the new ones
	err = s.KVLink(ctx, "p", []Link{{S: "lesson/p", P: "solution_of", O: "rule/r"}}, nil)
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "problem_of") || !strings.Contains(err.Error(), "solved_by") {
		t.Fatalf("solution_of: %v", err)
	}
}

func TestKVLinkedToNamesTheSubjectsOfAnObject(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"now/jur/api": "x", "waits/m/dns": "y", "fact/other": "z"})
	if err := s.KVLink(ctx, "p", []Link{
		{S: "now/jur/api", P: "applies_to", O: "zone/z1"},
		{S: "waits/m/dns", P: "affects", O: "zone/z1"},
		{S: "fact/other", P: "applies_to", O: "zone/z2"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.KVLinkedTo(ctx, "p", "zone/z1", time.Time{})
	if err != nil || len(got) != 2 || got[0] != "now/jur/api" || got[1] != "waits/m/dns" {
		t.Fatalf("%v %v", got, err)
	}
}

// A note under a stale prefix of the roles goes old past stale_after, one under a records prefix never, any other only
// by its expiry.
func TestKVReadMarksALiveKeyStalePastTheThreshold(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, GlobalProject, map[string]string{"system/stale": "state/ todo/", "system/records": "todo/done/", "system/stale_after": "12h"}, nil); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-13 * time.Hour).UTC().Format(kvStamp)
	for _, k := range []string{"state/a/api", "state/b/image", "a0/old", "todo/open/x", "todo/done/y", "a0/z"} {
		if _, err := s.w.ExecContext(ctx, `INSERT INTO kv(key, value, time, deleted) VALUES(?,'v',?,0)`, k, old); err != nil {
			t.Fatal(err)
		}
	}
	seed(t, s, map[string]string{"state/fresh": "v"})
	got, err := s.KVRead(ctx, "p", nil, []string{""}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"todo/open/x": true, "todo/done/y": false, "a0/z": false, "a0/old": false, "state/fresh": false, "state/a/api": true, "state/b/image": true}
	for _, e := range got {
		if e.Stale != want[e.Key] {
			t.Errorf("%s: stale %v, want %v", e.Key, e.Stale, want[e.Key])
		}
		if e.Age == "" {
			t.Errorf("%s: no age", e.Key)
		}
	}
	if got[0].Age != "13h" {
		t.Errorf("a0/old age %q, want 13h", got[0].Age)
	}
}

func TestKVAgeIsShort(t *testing.T) {
	for d, want := range map[time.Duration]string{
		5 * time.Second: "5s", 3 * time.Minute: "3m", 14 * time.Hour: "14h", 47 * time.Hour: "47h", 72 * time.Hour: "3d", -time.Second: "0s",
	} {
		if got := kvAge(d); got != want {
			t.Errorf("kvAge(%v) = %q, want %q", d, got, want)
		}
	}
}

// A key a live supersedes link points at is marked with the newer keys, sorted; a deleted link marks nothing; a set of names
// wider than one query (400) is read in parts and the last name is still marked.
func TestKVSupersededByNamesTheNewerKeys(t *testing.T) {
	ctx, s := context.Background(), open(t)
	set := map[string]string{"rule/new": "N", "rule/new2": "N2", "rule/gone": "G"}
	var names []string
	for i := range 450 {
		k := fmt.Sprintf("rule/old%03d", i)
		set[k], names = "O", append(names, k)
	}
	seed(t, s, set)
	var links []Link
	for _, k := range names {
		links = append(links, Link{S: "rule/new", P: KVSupersedes, O: k})
	}
	links = append(links, Link{S: "rule/new2", P: KVSupersedes, O: "rule/old449"}, Link{S: "rule/new", P: KVSupersedes, O: "rule/gone"})
	if err := s.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "p", nil, []Link{{S: "rule/new", P: KVSupersedes, O: "rule/gone"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.KVSupersededBy(ctx, "p", append(names, "rule/gone", "rule/new"), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 450 || !slices.Equal(got["rule/old449"], []string{"rule/new", "rule/new2"}) || got["rule/gone"] != nil || got["rule/new"] != nil {
		t.Fatalf("%d marked; old449 %v, gone %v, new %v", len(got), got["rule/old449"], got["rule/gone"], got["rule/new"])
	}
	if empty, err := s.KVSupersededBy(ctx, "p", nil, time.Time{}); err != nil || len(empty) != 0 {
		t.Fatalf("no names: %v %v", empty, err)
	}
}

// Every edge says who stated it (docs/kv-link-by.md): by is kept with the row, returned on both ends and on a walk's via,
// empty when the writer gave none (an older client, an older binary's row), refused when it is none of the owner's word
// (the role owner_by, owner by default), me, src.
func TestKVLinkKeepsWhoStatedEachEdge(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"rule/a": "A", "rule/b": "B", "fact/c": "C"})
	if err := s.KVLink(ctx, "p", []Link{
		{S: "rule/a", P: "decided_by", O: "chat:61644", By: "owner"},
		{S: "rule/a", P: "see_also", O: "rule/b", By: "me"},
		{S: "rule/a", P: "see_also", O: "tool.sh:10", By: "src"},
		{S: "fact/c", P: "applies_to", O: "rule/b"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	// as an older binary writes it: no by column named
	if _, err := s.w.ExecContext(ctx, `INSERT INTO kv_link(s, p, o, time, deleted, project) VALUES('rule/b', 'affects', 'fact/c', '2026-12-06T10:00:00.000000000Z', 0, 'p')`); err != nil {
		t.Fatal(err)
	}
	out, in, err := s.KVEdges(ctx, "p", []string{"rule/a", "rule/b", "fact/c"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	wantOut := []Edge{{P: "decided_by", O: "chat:61644", By: "owner"}, {P: "see_also", O: "rule/b", By: "me"}, {P: "see_also", O: "tool.sh:10", By: "src"}}
	if !slices.Equal(out["rule/a"], wantOut) {
		t.Fatalf("out of rule/a: %+v", out["rule/a"])
	}
	if !slices.Equal(in["rule/b"], []Edge{{S: "fact/c", P: "applies_to"}, {S: "rule/a", P: "see_also", By: "me"}}) {
		t.Fatalf("in of rule/b, the first with no by: %+v", in["rule/b"])
	}
	if !slices.Equal(out["rule/b"], []Edge{{P: "affects", O: "fact/c"}}) {
		t.Fatalf("an older binary's row reads by empty: %+v", out["rule/b"])
	}
	// the same edge again with another by: the last row decides
	if err := s.KVLink(ctx, "p", []Link{{S: "rule/a", P: "see_also", O: "rule/b", By: "owner"}}, nil); err != nil {
		t.Fatal(err)
	}
	walk, err := s.KVWalk(ctx, KVWalkIn{Project: "p", Start: []string{"fact/c"}, Depth: 3})
	if err != nil {
		t.Fatal(err)
	}
	var via []Via
	for _, r := range walk.Reached {
		via = append(via, r.Via)
	}
	if !slices.Contains(via, Via{S: "rule/a", P: "see_also", O: "rule/b", By: "owner"}) || !slices.Contains(via, Via{S: "fact/c", P: "applies_to", O: "rule/b", Inverse: "applied_by"}) {
		t.Fatalf("a walk's via carries the last by: %+v", via)
	}
	for name, l := range map[string]Link{"another word": {By: "boss"}, "upper case": {By: "OWNER"}, "a space": {By: " owner"}} {
		l.S, l.P, l.O = "fact/c", "see_also", "rule/a"
		if err := s.KVLink(ctx, "p", []Link{l}, nil); !errors.Is(err, ErrRefused) {
			t.Fatalf("by %s (%q): %v", name, l.By, err)
		}
	}
	if err := s.KVLink(ctx, "p", []Link{{S: "fact/c", P: "see_also", O: "rule/a", By: "me"}}, []Link{{S: "fact/c", P: "see_also", O: "rule/a", By: "src"}}); !errors.Is(err, ErrRefused) {
		t.Fatalf("one edge added and deleted at once, by apart: %v", err)
	}
}

// Under "*" several projects can hold one (s, p, o): the edge comes once, with the strongest by (the owner's word as the
// role owner_by names it, here a made-up one, then src, then me), never by the string order of the words.
func TestKVLinkAllProjectsReadsTheStrongestBy(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, GlobalProject, map[string]string{"system/owner_by": "boss"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ project, by string }{{"p1", "src"}, {"p2", "boss"}, {"p3", "me"}, {"p4", ""}} {
		if _, err := s.KVWrite(ctx, c.project, map[string]string{"rule/a": "A"}, nil); err != nil {
			t.Fatal(err)
		}
		if err := s.KVLink(ctx, c.project, []Link{{S: "rule/a", P: "decided_by", O: "chat:5", By: c.by}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.liveLinks(ctx, AllProjects, `s IN (%s)`, []string{"rule/a"}, time.Time{})
	if err != nil || !slices.Equal(got, []Link{{S: "rule/a", P: "decided_by", O: "chat:5", By: "boss"}}) {
		t.Fatalf("%+v %v", got, err)
	}
	if err := s.KVLink(ctx, "p2", nil, []Link{{S: "rule/a", P: "decided_by", O: "chat:5"}}); err != nil {
		t.Fatal(err)
	}
	if got, err = s.liveLinks(ctx, AllProjects, `s IN (%s)`, []string{"rule/a"}, time.Time{}); err != nil || len(got) != 1 || got[0].By != "src" {
		t.Fatalf("the owner's row deleted, the source's next: %+v %v", got, err)
	}
	for _, c := range []struct{ project, want string }{{"p1", "me"}, {"p3", ""}} {
		if err := s.KVLink(ctx, c.project, nil, []Link{{S: "rule/a", P: "decided_by", O: "chat:5"}}); err != nil {
			t.Fatal(err)
		}
		if got, err = s.liveLinks(ctx, AllProjects, `s IN (%s)`, []string{"rule/a"}, time.Time{}); err != nil || len(got) != 1 || got[0].By != c.want {
			t.Fatalf("%s's row deleted: %+v %v, want by %q", c.project, got, err, c.want)
		}
	}
}

// An add that does not say who (an older client, a retry) keeps the by the live edge has: unknown never erases the
// owner's word; an add that says another by replaces it; after a delete the edge starts over unknown.
func TestKVLinkWithoutByKeepsTheKnownBy(t *testing.T) {
	ctx, s := context.Background(), open(t)
	seed(t, s, map[string]string{"rule/a": "A"})
	l := Link{S: "rule/a", P: "decided_by", O: "chat:5"}
	by := func() string {
		t.Helper()
		out, _, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if len(out["rule/a"]) == 0 {
			return "none"
		}
		return out["rule/a"][0].By
	}
	for _, step := range []struct {
		add, del bool
		by, want string
	}{
		{add: true, by: "owner", want: "owner"},
		{add: true, by: "", want: "owner"},
		{add: true, by: "me", want: "me"},
		{add: true, by: "", want: "me"},
		{del: true, want: "none"},
		{add: true, by: "", want: ""},
	} {
		w := l
		w.By = step.by
		var err error
		if step.add {
			err = s.KVLink(ctx, "p", []Link{w}, nil)
		} else {
			err = s.KVLink(ctx, "p", nil, []Link{w})
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := by(); got != step.want {
			t.Fatalf("after %+v: by %q, want %q", step, got, step.want)
		}
	}
}

// A global edge holds the by for every project that has no row of its own: a project's add without by keeps it.
func TestKVLinkWithoutByKeepsAGlobalBy(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, GlobalProject, map[string]string{"rule/g": "G"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, GlobalProject, []Link{{S: "rule/g", P: "decided_by", O: "chat:9", By: "owner"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "p", []Link{{S: "rule/g", P: "decided_by", O: "chat:9"}}, nil); err != nil {
		t.Fatal(err)
	}
	out, _, err := s.KVEdges(ctx, "p", []string{"rule/g"}, time.Time{})
	if err != nil || !slices.Equal(out["rule/g"], []Edge{{P: "decided_by", O: "chat:9", By: "owner"}}) {
		t.Fatalf("%+v %v", out, err)
	}
}

// A link whose subject is its own object says nothing (a rewritten key keeps its old value in its history), so the
// store refuses it whoever writes it: in a project, in the global notes with or without global/ on the object, and the
// whole call writes nothing. The same name in another project is another key and links; a delete of a self edge
// written before the guard still works, so it can be cleaned up. The same check refuses a supersedes edge that closes a
// cycle through live edges (this is the wiring of the store to linkLoops: TestLinkLoops holds the cases): unless the call
// also deletes the edge that leads back, and a global edge read from a project is no edge of the project's own keys.
func TestKVLinkRefusesAKeyLinkedToItself(t *testing.T) {
	ctx, s := context.Background(), twoProjects(t)
	if _, err := s.KVWrite(ctx, GlobalProject, map[string]string{"rule/g": "G", "rule/x": "X", "rule/y": "Y"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "A", map[string]string{"rule/b": "B", "rule/x": "X", "rule/y": "Y"}, nil); err != nil {
		t.Fatal(err)
	}
	inA, inGlobal := Link{S: "rule/a", P: "see_also", O: "chat:7"}, Link{S: "rule/g", P: "see_also", O: "chat:7"}
	for _, c := range []struct {
		project  string
		ok, self Link
		want     string
	}{
		{"A", inA, Link{S: "rule/a", P: KVSupersedes, O: "rule/a"}, "link rule/a supersedes rule/a"},
		{"A", inA, Link{S: "rule/a", P: "see_also", O: "rule/a", OProject: "A"}, "link rule/a see_also rule/a"},
		{"A", inA, Link{S: "global/rule/g", P: KVSupersedes, O: "global/rule/g"}, "link global/rule/g supersedes global/rule/g"},
		{"A", inA, Link{S: "global/rule/g", P: KVSupersedes, O: "rule/g"}, "link global/rule/g supersedes rule/g"},
		{GlobalProject, inGlobal, Link{S: "rule/g", P: KVSupersedes, O: "rule/g"}, "link rule/g supersedes rule/g"},
	} {
		err := s.KVLink(ctx, c.project, []Link{c.ok, c.self}, nil)
		want := c.want + ": a key never links to itself (its history keeps the old value)"
		if !errors.Is(err, ErrRefused) || !strings.HasSuffix(err.Error(), want) {
			t.Fatalf("%+v: got %v, want refused %q", c.self, err, want)
		}
	}
	if out := outOf(t, s, "A", "rule/a"); len(out) != 0 {
		t.Fatalf("a refused call linked: %+v", out)
	}
	if out := outOf(t, s, GlobalProject, "rule/g"); len(out) != 0 {
		t.Fatalf("a refused call linked in the global notes: %+v", out)
	}
	other := []Link{{S: "rule/a", P: "see_also", O: "rule/a", OProject: "B"}, {S: "rule/a", P: "see_also", O: "global/rule/a"}}
	if err := s.KVLink(ctx, "A", other, nil); err != nil {
		t.Fatalf("the same name in another scope is another key: %v", err)
	}
	back := Link{S: "rule/b", P: KVSupersedes, O: "rule/a"}
	closing := Link{S: "rule/a", P: KVSupersedes, O: "rule/b"}
	if err := s.KVLink(ctx, "A", []Link{back}, nil); err != nil {
		t.Fatalf("an acyclic supersedes: %v", err)
	}
	err := s.KVLink(ctx, "A", []Link{closing}, nil)
	if want := "link rule/a supersedes rule/b: closes the cycle rule/a > rule/b > rule/a"; !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), want) {
		t.Fatalf("a supersedes cycle: got %v, want refused %q", err, want)
	}
	if err := s.KVLink(ctx, "A", []Link{closing}, []Link{back}); err != nil {
		t.Fatalf("the call deletes the edge that led back: %v", err)
	}
	if err := s.KVLink(ctx, GlobalProject, []Link{{S: "rule/y", P: KVSupersedes, O: "rule/x"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "A", []Link{{S: "rule/x", P: KVSupersedes, O: "rule/y"}}, nil); err != nil {
		t.Fatalf("a global edge is no edge of the project's own keys: %v", err)
	}
	err = s.KVLink(ctx, GlobalProject, []Link{{S: "rule/x", P: KVSupersedes, O: "rule/y"}}, nil)
	if want := "closes the cycle global/rule/x > global/rule/y > global/rule/x"; !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), want) {
		t.Fatalf("a cycle in the global notes: got %v, want refused %q", err, want)
	}
	col, err := s.writeScope(ctx, "A")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.ExecContext(ctx, `INSERT INTO kv_link(s, p, o, time, deleted, project, stated_by, o_project) VALUES(?,?,?,?,0,?,'me','')`,
		"rule/a", KVSupersedes, "rule/a", time.Now().UTC().Format(kvStamp), col); err != nil {
		t.Fatal(err)
	}
	isSelf := func(e Edge) bool { return e.P == KVSupersedes && e.O == "rule/a" }
	if out := outOf(t, s, "A", "rule/a"); !slices.ContainsFunc(out, isSelf) {
		t.Fatalf("the old self edge is not live before its delete: %+v", out)
	}
	if err := s.KVLink(ctx, "A", nil, []Link{{S: "rule/a", P: KVSupersedes, O: "rule/a"}}); err != nil {
		t.Fatalf("a delete of an old self edge: %v", err)
	}
	if out := outOf(t, s, "A", "rule/a"); slices.ContainsFunc(out, isSelf) {
		t.Fatalf("the self edge is still live: %+v", out)
	}
}
