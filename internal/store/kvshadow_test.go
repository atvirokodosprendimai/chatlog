// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

// known/hookon-deleted-project-shadows-global-0028: a project's deleted copy of a key, or of a link, must never hide the
// live global one in a read that merges the project over the global notes (kvshadow_words.md).
func TestADeletedProjectNoteNeverHidesALiveGlobalOne(t *testing.T) {
	ctx, s := context.Background(), open(t)
	const key = "hook/on/posttool/x"
	if _, err := s.KVWrite(ctx, "alpha", map[string]string{GlobalPrefix + key: "on"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "alpha", map[string]string{key: "on"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "alpha", nil, []string{key}); err != nil {
		t.Fatal(err)
	}

	// (a) kv_read by prefix, and with_deleted: the global live row only
	if got := valuesIn(t, s, "alpha", "hook/on/"); got != key+"=on@global" {
		t.Errorf("(a) KVRead hook/on/ from alpha: %q, want the global note", got)
	}
	if got, err := s.KVReadFull(ctx, "alpha", nil, []string{"hook/on/"}, time.Time{}, true, false); err != nil ||
		len(got) != 1 || got[0].Project != GlobalProject || got[0].DeletedAt != nil {
		t.Errorf("(a) with_deleted: %+v %v, want the global live row only", got, err)
	}

	// (b) kv_search's paths: by words (KVFind, the hook rag), by rid (KVLatest), and KVHeads
	found, err := s.KVFind(ctx, KVFindIn{Project: "alpha", Query: "posttool", Prefix: "hook/on/"})
	if err != nil || len(found) != 1 || found[0].Project != GlobalProject {
		t.Errorf("(b) KVFind: %+v %v, want the global note", found, err)
	}
	rids := make([]int64, 20)
	for i := range rids {
		rids[i] = int64(i + 1)
	}
	latest, err := s.KVLatest(ctx, "alpha", rids, "hook/on/")
	if err != nil || len(latest) != 1 {
		t.Errorf("(b) KVLatest: %+v %v, want the global note", latest, err)
	}
	for _, e := range latest {
		if e.Project != GlobalProject || e.Key != key {
			t.Errorf("(b) KVLatest: %+v", e)
		}
	}
	heads, err := s.KVHeads(ctx, "alpha", "hook/on/")
	if err != nil || len(heads) != 1 || heads[0].Project != GlobalProject {
		t.Errorf("(b) KVHeads: %+v %v, want the global note", heads, err)
	}

	// (c) KVLink's subject check (liveKey): the key is live through the global note
	if err := s.KVLink(ctx, "alpha", []Link{{S: key, P: "see_also", O: "fact/y"}}, nil); err != nil {
		t.Errorf("(c) a link from the key is refused: %v", err)
	}

	// (d) a global link and a deleted project copy of the same (s, p, o): the global link stands in alpha
	if _, err := s.KVWrite(ctx, "alpha", map[string]string{GlobalPrefix + "rule/g": "a global rule"}, nil); err != nil {
		t.Fatal(err)
	}
	glob := Link{S: GlobalPrefix + "rule/g", P: "applies_to", O: "sit/x", By: ByOwner}
	own := Link{S: "rule/g", P: "applies_to", O: "sit/x"}
	if err := s.KVLink(ctx, "alpha", []Link{glob}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "alpha", []Link{own}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "alpha", nil, []Link{own}); err != nil {
		t.Fatal(err)
	}
	want := []Edge{{P: "applies_to", O: "sit/x", By: ByOwner}}
	if out, _, err := s.KVEdges(ctx, "alpha", []string{"rule/g"}, time.Time{}); err != nil || !slices.Equal(out["rule/g"], want) {
		t.Errorf("(d) KVEdges from alpha: %+v %v, want %+v", out, err, want)
	}
	// (e) liveBy: an add with no by, over the deleted project copy, keeps the live global link's by
	if err := s.KVLink(ctx, "alpha", []Link{own}, nil); err != nil {
		t.Fatal(err)
	}
	if out, _, err := s.KVEdges(ctx, "alpha", []string{"rule/g"}, time.Time{}); err != nil || !slices.Equal(out["rule/g"], want) {
		t.Errorf("(e) the re-added project copy: %+v %v, want the global by kept %+v", out, err, want)
	}
}

// A project's own LIVE value still wins over the global note: the way to mute a global hook note is to write "off".
func TestAProjectsOwnLiveValueStillWinsOverTheGlobalOne(t *testing.T) {
	ctx, s := context.Background(), open(t)
	const key = "hook/on/posttool/x"
	s.KVWrite(ctx, "alpha", map[string]string{GlobalPrefix + key: "on"}, nil)
	s.KVWrite(ctx, "alpha", map[string]string{key: "off"}, nil)
	if got := valuesIn(t, s, "alpha", "hook/on/"); got != key+"=off@alpha" {
		t.Errorf("KVRead: %q, want the project's off", got)
	}
	if found, err := s.KVFind(ctx, KVFindIn{Project: "alpha", Query: "posttool"}); err != nil || len(found) != 1 || found[0].Value != "off" {
		t.Errorf("KVFind: %+v %v, want the project's off only", found, err)
	}
	if heads, err := s.KVHeads(ctx, "alpha", "hook/on/"); err != nil || len(heads) != 1 || heads[0].Value != "off" {
		t.Errorf("KVHeads: %+v %v, want the project's off only", heads, err)
	}
}

// kv_search with with_deleted answers as kv_read with_deleted: where the project deleted a key and the global note is
// live, the global row only, never the project's deleted row beside it.
func TestWithDeletedASearchReturnsTheGlobalRowOnlyAsAReadDoes(t *testing.T) {
	ctx, s := context.Background(), open(t)
	const key = "hook/on/posttool/x"
	s.KVWrite(ctx, "alpha", map[string]string{GlobalPrefix + key: "on"}, nil)
	s.KVWrite(ctx, "alpha", map[string]string{key: "own"}, nil)
	s.KVWrite(ctx, "alpha", nil, []string{key})
	found, err := s.KVFind(ctx, KVFindIn{Project: "alpha", Query: "posttool", WithDeleted: true})
	if err != nil || len(found) != 1 || found[0].Project != GlobalProject || found[0].DeletedAt != nil {
		t.Errorf("KVFind with_deleted: %+v %v, want the global live row only", found, err)
	}
	rids := make([]int64, 20)
	for i := range rids {
		rids[i] = int64(i + 1)
	}
	latest, err := s.KVLatestWith(ctx, "alpha", rids, "", true)
	if err != nil || len(latest) != 1 {
		t.Errorf("KVLatestWith with_deleted: %+v %v, want the global live row only", latest, err)
	}
	for _, e := range latest {
		if e.Project != GlobalProject || e.DeletedAt != nil {
			t.Errorf("KVLatestWith with_deleted: %+v", e)
		}
	}
}
