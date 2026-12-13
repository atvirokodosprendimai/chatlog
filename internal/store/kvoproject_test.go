// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// twoProjects: project A (alias A) holds rule/a; project B (alias B) holds zone/b. A note of one is not a key of the other.
func twoProjects(t *testing.T) *Store {
	t.Helper()
	ctx, s := testCtx, open(t)
	for _, p := range []struct{ key, alias, note, head string }{{keyA, "A", "rule/a", "RULE A"}, {keyB, "B", "zone/b", "ZONE B"}} {
		if err := s.AddAlias(ctx, p.key, p.alias); err != nil {
			t.Fatal(err)
		}
		if _, err := s.KVWrite(ctx, p.alias, map[string]string{p.note: p.head}, nil); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func outOf(t *testing.T, s *Store, project, key string) []Edge {
	t.Helper()
	out, _, err := s.KVEdges(testCtx, project, []string{key}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return out[key]
}

func walkFrom(t *testing.T, s *Store, project, key string) []Reached {
	t.Helper()
	out, err := s.KVWalk(testCtx, KVWalkIn{Project: project, Start: []string{key}, Depth: 3})
	if err != nil {
		t.Fatal(err)
	}
	return out.Reached
}

// A link of B that names o_project A reaches A's rule/a from B, with its head and A's label; the same link without
// o_project does not (known/example-cross-link); the two are two edges, and a delete names which one.
func TestKVLinkOProjectReachesTheObjectInItsProject(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	plain := Link{S: "zone/b", P: "applies_to", O: "rule/a"}
	cross := Link{S: "zone/b", P: "applies_to", O: "rule/a", OProject: "A"}
	if err := s.KVLink(ctx, "B", []Link{plain}, nil); err != nil {
		t.Fatal(err)
	}
	if got := walkFrom(t, s, "B", "zone/b"); len(got) != 0 {
		t.Fatalf("without o_project B's walk reaches nothing (B has no rule/a): %+v", got)
	}
	if err := s.KVLink(ctx, "B", []Link{cross}, nil); err != nil {
		t.Fatal(err)
	}
	want := Reached{Key: "rule/a", Project: "A", Head: "RULE A", Depth: 2, Via: Via{S: "zone/b", P: "applies_to", O: "rule/a", Inverse: "applied_by"}}
	if got := walkFrom(t, s, "B", "zone/b"); len(got) != 1 || !reachedEq(got[0], want) {
		t.Fatalf("from B, depth 3:\n%+v\nwant\n%+v", got, want)
	}
	if got := outOf(t, s, "B", "zone/b"); !slices.Equal(got, []Edge{{P: "applies_to", O: "rule/a"}, {P: "applies_to", O: "rule/a", OProject: "A"}}) {
		t.Fatalf("two edges, the cross one with its project: %+v", got)
	}
	// the subject's own project is the edge without o_project: no third edge
	if err := s.KVLink(ctx, "B", []Link{{S: "zone/b", P: "applies_to", O: "rule/a", OProject: "B"}}, nil); err != nil {
		t.Fatal(err)
	}
	if got := outOf(t, s, "B", "zone/b"); len(got) != 2 {
		t.Fatalf("o_project naming the subject's own project is the plain edge: %+v", got)
	}
	if err := s.KVLink(ctx, "B", nil, []Link{cross}); err != nil {
		t.Fatal(err)
	}
	if got := outOf(t, s, "B", "zone/b"); !slices.Equal(got, []Edge{{P: "applies_to", O: "rule/a"}}) {
		t.Fatalf("the delete with o_project removes only that edge: %+v", got)
	}
	if got := walkFrom(t, s, "B", "zone/b"); len(got) != 0 {
		t.Fatalf("after the delete B's walk reaches nothing: %+v", got)
	}
}

func reachedEq(a, b Reached) bool {
	return a.Key == b.Key && a.Project == b.Project && a.Head == b.Head && a.Depth == b.Depth && a.Via == b.Via && a.Object == b.Object
}

// B's own rule/a and A's rule/a are two ends: a walk reaches both, each with its own head; B's rule/a has no in-edge from
// the cross link, and linked_to tells them apart by linked_to_project.
func TestKVLinkOProjectKeepsTheSameKeyOfTwoProjectsApart(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	if _, err := s.KVWrite(ctx, "B", map[string]string{"rule/a": "RULE B"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "B", []Link{{S: "zone/b", P: "applies_to", O: "rule/a", OProject: "A"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, in, err := s.KVEdges(ctx, "B", []string{"rule/a"}, time.Time{}); err != nil || len(in["rule/a"]) != 0 {
		t.Fatalf("B's rule/a is not the object of a link to A's: %+v %v", in, err)
	}
	if subj, err := s.KVLinkedTo(ctx, "B", "rule/a", time.Time{}); err != nil || len(subj) != 0 {
		t.Fatalf("linked_to rule/a in B, no project: %v %v", subj, err)
	}
	if subj, err := s.KVLinked(ctx, KVLinkedIn{Project: "B", O: "rule/a", OProject: "A"}); err != nil || !slices.Equal(subj, []string{"zone/b"}) {
		t.Fatalf("linked_to rule/a in A: %v %v", subj, err)
	}
	if err := s.KVLink(ctx, "B", []Link{{S: "zone/b", P: "see_also", O: "rule/a"}}, nil); err != nil {
		t.Fatal(err)
	}
	got := walkFrom(t, s, "B", "zone/b")
	if len(got) != 2 || got[0].Project != "A" || got[0].Head != "RULE A" || got[1].Project != "" || got[1].Head != "RULE B" {
		t.Fatalf("both rule/a, each read in its project: %+v", got)
	}
}

// o_project names one project: "*" and global are refused, and an object under global/ names its scope already.
func TestKVLinkOProjectRefusesAllAndGlobal(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	for name, l := range map[string]Link{
		"every project": {S: "zone/b", P: "see_also", O: "rule/a", OProject: AllProjects},
		"global":        {S: "zone/b", P: "see_also", O: "rule/a", OProject: GlobalProject},
		"global/ twice": {S: "zone/b", P: "see_also", O: "global/rule/a", OProject: "A"},
		"a pointer":     {S: "zone/b", P: "see_also", O: "chat:12", OProject: "A"},
		"a commit":      {S: "zone/b", P: "see_also", O: "repo@0074db3", OProject: "A"},
	} {
		if err := s.KVLink(ctx, "B", []Link{l}, nil); !errors.Is(err, ErrRefused) {
			t.Fatalf("%s: %v", name, err)
		} else if name == "global" && !strings.Contains(err.Error(), "global/rule/a") {
			t.Fatalf("the refusal names the way: %v", err)
		}
	}
	if got := outOf(t, s, "B", "zone/b"); len(got) != 0 {
		t.Fatalf("a refused link was written: %+v", got)
	}
	if _, err := s.KVLinked(ctx, KVLinkedIn{Project: "B", O: "rule/a", OProject: AllProjects}); !errors.Is(err, ErrRefused) {
		t.Fatalf("linked_to_project *: %v", err)
	}
}

// A name no project has (a typo) is refused on add, named, with the way to list the projects, and so is a read of the
// links into it (linked_to_project): never an empty answer for a typo; a delete stays lenient, so a
// link written wrong can always be removed.
func TestKVLinkOProjectRefusesAnUnknownProjectOnAdd(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	typo := Link{S: "zone/b", P: "see_also", O: "rule/a", OProject: "tunel"}
	if err := s.KVLink(ctx, "B", []Link{typo}, nil); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), `"tunel"`) || !strings.Contains(err.Error(), "chatlog project ls") {
		t.Fatalf("an unknown project on add: %v", err)
	}
	if got := outOf(t, s, "B", "zone/b"); len(got) != 0 {
		t.Fatalf("a refused link was written: %+v", got)
	}
	if _, err := s.KVLinked(ctx, KVLinkedIn{Project: "B", O: "rule/a", OProject: "tunel"}); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), `"tunel"`) || !strings.Contains(err.Error(), "chatlog project ls") {
		t.Fatalf("linked_to_project naming an unknown project: %v", err)
	}
	if err := s.KVLink(ctx, "B", nil, []Link{typo}); err != nil {
		t.Fatalf("a delete naming an unknown project: %v", err)
	}
}

// The refusal of an edge both added and deleted names its o_project, so the two edges of one (s, p, o) are told apart.
func TestKVLinkOProjectBothAddedAndDeletedNamesTheProject(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	l := Link{S: "zone/b", P: "see_also", O: "rule/a", OProject: "A"}
	if err := s.KVLink(ctx, "B", []Link{l}, []Link{l}); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "o_project A") {
		t.Fatalf("both added and deleted: %v", err)
	}
}

// linked_to with linked_to_project reads every project's links with project "*": the cross link is found by its
// project, and is no link into a rule/a without one.
func TestKVLinkOProjectLinkedFromEveryProject(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	if err := s.KVLink(ctx, "B", []Link{{S: "zone/b", P: "applies_to", O: "rule/a", OProject: "A"}}, nil); err != nil {
		t.Fatal(err)
	}
	if subj, err := s.KVLinked(ctx, KVLinkedIn{Project: AllProjects, O: "rule/a", OProject: "A"}); err != nil || !slices.Equal(subj, []string{"zone/b"}) {
		t.Fatalf(`"*", linked_to_project A: %v %v`, subj, err)
	}
	if subj, err := s.KVLinked(ctx, KVLinkedIn{Project: AllProjects, O: "rule/a"}); err != nil || len(subj) != 0 {
		t.Fatalf(`"*", no linked_to_project: %v %v`, subj, err)
	}
}

// A row an older binary wrote names no o_project: the column's default reads it as the edge it always was, its by as
// stored even when no role names that word now.
func TestKVLinkOProjectOldRowReadsAsBefore(t *testing.T) {
	ctx, s := testCtx, twoProjects(t)
	if _, err := s.w.ExecContext(ctx, `INSERT INTO kv_link(s, p, o, time, deleted, project, stated_by) VALUES('zone/b', 'see_also', 'chat:1', '2026-12-01T00:00:00.000000000Z', 0, ?, 'boss')`, keyB); err != nil {
		t.Fatal(err)
	}
	if got := outOf(t, s, "B", "zone/b"); !slices.Equal(got, []Edge{{P: "see_also", O: "chat:1", By: "boss"}}) {
		t.Fatalf("the old row: %+v", got)
	}
}
