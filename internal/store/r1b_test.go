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

// With deleted, a key whose project row and global row are both deleted is the project's row only, as kvLast reads it:
// a read by rid (kv_search) never returns two rows of one key.
func TestKVLatestWithDeletedBothTombstonesIsTheProjectsRow(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, keyA, map[string]string{"fact/x": "P", "global/fact/x": "G"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, keyA, nil, []string{"fact/x", "global/fact/x"}); err != nil {
		t.Fatal(err)
	}
	var rids []int64
	rows, err := s.r.QueryContext(ctx, `SELECT rid FROM kv`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var r int64
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		rids = append(rids, r)
	}
	rows.Close()
	got, err := s.KVLatestWith(ctx, keyA, rids, "", true)
	if err != nil {
		t.Fatal(err)
	}
	var ps []string
	for _, e := range got {
		ps = append(ps, e.Key+"@"+e.Project)
	}
	if len(got) != 1 || ps[0] != "fact/x@"+shortKey(keyA) {
		t.Fatalf("both deleted: %v", ps)
	}
}

// A folder whose name is a hex word two keys start with resolves by its path; the ambiguous short sha does not refuse it.
func TestProjectNamedAPathBeatsAnAmbiguousHexHead(t *testing.T) {
	ctx, s := pathFixture(t)
	k1, k2 := "beef111"+strings.Repeat("5", 33), "beef222"+strings.Repeat("6", 33)
	for _, k := range []string{k1, k2} {
		if _, err := s.KVWrite(ctx, k, map[string]string{"rule/b": "B"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	s.roots = append(s.roots.(fakeRoots), ProjectRoot{Root: "/ws/beef", Key: k1})
	if err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "see_also", O: "rule/b", OProject: "beef"}}, nil); err != nil {
		t.Fatalf("the folder beef: %v", err)
	}
	if got := outOf(t, s, pathKeyC, "island/x"); len(got) != 1 || got[0].OProject != "beef" {
		t.Fatalf("%+v", got)
	}
}

// A delete finds the live edge: a name that no longer resolves matches the live edge whose o_project reads as that
// label; a name matching none is refused, naming the live ones.
func TestKVLinkDeleteFindsTheLiveEdgeByItsLabel(t *testing.T) {
	ctx, s := pathFixture(t)
	keyN := "f0f0f0f" + strings.Repeat("7", 33) // a project known only by its root: no alias, no notes
	s.roots = append(s.roots.(fakeRoots), ProjectRoot{Root: "/ws/newproj", Key: keyN})
	l := Link{S: "island/x", P: "see_also", O: "rule/n", OProject: "newproj"}
	if err := s.KVLink(ctx, pathKeyC, []Link{l}, nil); err != nil {
		t.Fatal(err)
	}
	s.roots = s.roots.(fakeRoots)[:3] // the root is gone from the cache: the edge reads as the short key
	if got := outOf(t, s, pathKeyC, "island/x"); len(got) != 1 || got[0].OProject != "[f0f0f0f]" {
		t.Fatalf("%+v", got)
	}
	err := s.KVLink(ctx, pathKeyC, nil, []Link{{S: "island/x", P: "see_also", O: "rule/n", OProject: "nosuch"}})
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "[f0f0f0f]") {
		t.Fatalf("a name matching no live edge: %v", err)
	}
	if err := s.KVLink(ctx, pathKeyC, nil, []Link{{S: "island/x", P: "see_also", O: "rule/n", OProject: "[f0f0f0f]"}}); err != nil {
		t.Fatal(err)
	}
	if got := outOf(t, s, pathKeyC, "island/x"); len(got) != 0 {
		t.Fatalf("the delete by label left: %+v", got)
	}
}

// Caps: o_project over 256 bytes and a name with a control character are refused; a uses note reads its first 20 names
// and says how many it did not read.
func TestOProjectAndUsesCaps(t *testing.T) {
	ctx, s := pathFixture(t)
	for name, op := range map[string]string{"long": strings.Repeat("a", 257), "control": "deployments/et\x01ar"} {
		if err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "see_also", O: "rule/d", OProject: op}}, nil); !errors.Is(err, ErrRefused) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	names := []string{"deployments"}
	for i := 1; i <= 20; i++ {
		names = append(names, fmt.Sprintf("nosuch%d", i))
	}
	usesWrite(t, s, pathKeyC, map[string]string{UsesKey: strings.Join(append(names, "billing"), " ")})
	u, err := s.Uses(ctx, UsesIn{Project: pathKeyC})
	if err != nil || !slices.Equal(u.Labels, []string{"deployments"}) || !slices.Contains(u.Unknown, "nosuch19") ||
		slices.Contains(u.Unknown, "nosuch20") || !strings.Contains(u.Unknown[len(u.Unknown)-1], "2 more") {
		t.Fatalf("22 names: %+v %v", u, err)
	}
}

// A uses name that resolves to nothing is said: Unknown names it.
func TestUsesSaysTheNamesItCouldNotRead(t *testing.T) {
	ctx, s := pathFixture(t)
	usesWrite(t, s, pathKeyC, map[string]string{UsesKey: "deployments, billng, *"})
	if u, err := s.Uses(ctx, UsesIn{Project: pathKeyC}); err != nil || !slices.Equal(u.Labels, []string{"deployments"}) || !slices.Equal(u.Unknown, []string{"billng"}) {
		t.Fatalf("%+v %v", u, err)
	}
}

// A request names its project by path too: the label a uses row shows reads back as that project.
func TestProjectForTakesAPathLabel(t *testing.T) {
	ctx, s := pathFixture(t)
	for name, want := range map[string]string{"billing": pathKeyT, "dep": pathKeyD, "deployments/etar_lt": pathKeyD, "nosuch": "nosuch", "*": AllProjects} {
		if got, err := s.ProjectFor(ctx, ProjectForIn{Reader: pathKeyC, Name: name}); err != nil || got.Key != want {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}
}

// One request reads the root cache once, however many reads name projects in it; a store that cannot write says so.
func TestRootCacheReadOncePerRequestAndPutRootKeyErrs(t *testing.T) {
	ctx, s := pathFixture(t)
	usesWrite(t, s, pathKeyC, map[string]string{UsesKey: "deployments"})
	if err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "see_also", O: "rule/d", OProject: "deployments"}}, nil); err != nil {
		t.Fatal(err)
	}
	reads := 0
	s.roots = countRoots{s.roots.(fakeRoots), &reads}
	rctx := WithUses(WithRoot(ctx, "/ws/chatlog"))
	if _, err := s.KVRead(rctx, pathKeyC, nil, []string{"rule/"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.KVEdges(rctx, pathKeyC, []string{"island/x"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Uses(rctx, UsesIn{Project: pathKeyC}); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Fatalf("one request read the root cache %d times", reads)
	}
	closed := open(t)
	closed.Close()
	if err := closed.putRootKey("/x", keyA); err == nil {
		t.Fatal("a root the store could not write reports no error")
	}
}
