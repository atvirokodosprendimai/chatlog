// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// decideLinkDel: live in the scope ends the edge; live nowhere, or only in the global notes while called in a project,
// ends nothing and says so; a repeat of an edge in one call counts once.
func TestDecideLinkDel(t *testing.T) {
	a := Link{S: "rule/a", P: "see_also", O: "rule/b"}
	b := Link{S: "rule/a", P: "see_also", O: "rule/c"}
	for _, c := range []struct {
		name string
		in   []LinkDelProbe
		want LinkDelOut
	}{
		{"live in scope", []LinkDelProbe{{Link: a, Here: true}}, LinkDelOut{Ended: []int{0}}},
		{"live nowhere", []LinkDelProbe{{Link: a}}, LinkDelOut{NotFound: []KVLinkMiss{{Link: a}}}},
		{"live only in global", []LinkDelProbe{{Link: a, Global: true}}, LinkDelOut{NotFound: []KVLinkMiss{{Link: a, HeldIn: "global"}}}},
		{"mixed", []LinkDelProbe{{Link: a, Here: true}, {Link: b}}, LinkDelOut{Ended: []int{0}, NotFound: []KVLinkMiss{{Link: b}}}},
		{"repeat counts once", []LinkDelProbe{{Link: a, Here: true}, {Link: a, Here: true}}, LinkDelOut{Ended: []int{0}}},
	} {
		if got := decideLinkDel(LinkDelIn{Probes: c.in}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// Through the store: a delete of a live edge ends it and counts 1; of one that is not live writes no row and is named;
// of a global edge from a project says global holds it, and the edge stays.
func TestKVLinkDelCountsOnlyLiveEdges(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "A", "global/rule/g": "G"}, nil); err != nil {
		t.Fatal(err)
	}
	own := Link{S: "rule/a", P: "see_also", O: "rule/b"}
	glob := Link{S: "global/rule/g", P: "see_also", O: "rule/b"}
	gone := Link{S: "rule/a", P: "see_also", O: "rule/never"}
	globDel := Link{S: "rule/g", P: "see_also", O: "rule/b"} // from a project the same edge is not its own
	if err := s.KVLink(ctx, "p", []Link{own, glob}, nil); err != nil {
		t.Fatal(err)
	}
	rows := func() int {
		var n int
		if err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM kv_link`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rows()
	got, err := s.KVLinkOut(ctx, "p", nil, []Link{own, globDel, gone})
	if err != nil {
		t.Fatal(err)
	}
	want := []KVLinkMiss{{Link: globDel, HeldIn: "global"}, {Link: gone}}
	if got.Deleted != 1 || !reflect.DeepEqual(got.NotFound, want) {
		t.Errorf("deleted %d, not found %+v, want 1 and %+v", got.Deleted, got.NotFound, want)
	}
	if n := rows(); n != before+1 {
		t.Errorf("rows %d, want %d: only the live edge writes a tombstone", n, before+1)
	}
	if live, err := s.liveLinks(ctx, "p", `s IN (%s)`, []string{"rule/g"}, time.Time{}); err != nil || len(live) != 1 {
		t.Errorf("the global edge stays live: %+v %v", live, err)
	}
	again, err := s.KVLinkOut(ctx, "p", nil, []Link{own})
	if err != nil || again.Deleted != 0 || len(again.NotFound) != 1 || rows() != before+1 {
		t.Errorf("a second delete of the same edge: %+v %v rows %d", again, err, rows())
	}
}
