// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// islandSkip leaves out a global note that applies_to an island the follows do not reach; a project note, a note with no
// island edge, and a note of a followed island (by name, by island/, by a global/ spelling) are kept, in order.
func TestIslandSkipLeavesOutOnlyGlobalNotesOfIslandsNotFollowed(t *testing.T) {
	g := store.GlobalProject
	toX := []store.Edge{{P: "applies_to", O: "island/x"}}
	cases := []struct {
		name        string
		notes       []store.KV
		out         map[string][]store.Edge
		follows     []string
		wantKept    []string
		wantSkipped int
		wantIslands []string
	}{
		{name: "a project note of an island is kept", notes: []store.KV{{Key: "lesson/p", Project: "webshop"}},
			out: map[string][]store.Edge{"lesson/p": toX}, wantKept: []string{"lesson/p"}},
		{name: "a global note with no island edge is kept", notes: []store.KV{{Key: "lesson/b", Project: g}},
			out: map[string][]store.Edge{"lesson/b": {{P: "see_also", O: "island/x"}}}, wantKept: []string{"lesson/b"}},
		{name: "a global island note, no follow: left out", notes: []store.KV{{Key: "lesson/a", Project: g}, {Key: "lesson/b", Project: g}},
			out: map[string][]store.Edge{"lesson/a": toX}, wantKept: []string{"lesson/b"}, wantSkipped: 1, wantIslands: []string{"x"}},
		{name: "the edge under the bare key counts for a key read with global/", notes: []store.KV{{Key: "global/lesson/a", Project: g}},
			out: map[string][]store.Edge{"lesson/a": toX}, wantSkipped: 1, wantIslands: []string{"x"}},
		{name: "followed by name", notes: []store.KV{{Key: "lesson/a", Project: g}},
			out: map[string][]store.Edge{"lesson/a": toX}, follows: []string{"island/x"}, wantKept: []string{"lesson/a"}},
		{name: "followed by island/", notes: []store.KV{{Key: "lesson/a", Project: g}},
			out: map[string][]store.Edge{"lesson/a": toX}, follows: []string{"now/", "island/"}, wantKept: []string{"lesson/a"}},
		{name: "followed by a global/ spelling", notes: []store.KV{{Key: "lesson/a", Project: g}},
			out: map[string][]store.Edge{"lesson/a": toX}, follows: []string{"global/island/x"}, wantKept: []string{"lesson/a"}},
		{name: "another island followed: left out", notes: []store.KV{{Key: "lesson/a", Project: g}},
			out: map[string][]store.Edge{"lesson/a": toX}, follows: []string{"island/y"}, wantSkipped: 1, wantIslands: []string{"x"}},
		{name: "one of two islands followed: kept", notes: []store.KV{{Key: "lesson/a", Project: g}},
			out: map[string][]store.Edge{"lesson/a": {{P: "applies_to", O: "island/x"}, {P: "applies_to", O: "island/y"}}}, follows: []string{"island/y"}, wantKept: []string{"lesson/a"}},
		{name: "the names of the notes left out, sorted, each once", notes: []store.KV{{Key: "lesson/a", Project: g}, {Key: "lesson/c", Project: g}, {Key: "lesson/d", Project: g}},
			out:         map[string][]store.Edge{"lesson/a": {{P: "applies_to", O: "island/y"}}, "lesson/c": toX, "lesson/d": {{P: "applies_to", O: "island/y"}}},
			wantSkipped: 3, wantIslands: []string{"x", "y"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kept, skipped, islands := islandSkip(c.notes, c.out, c.follows)
			var keys []string
			for _, n := range kept {
				keys = append(keys, n.Key)
			}
			if !slices.Equal(keys, c.wantKept) || skipped != c.wantSkipped || !slices.Equal(islands, c.wantIslands) {
				t.Fatalf("kept %v skipped %d islands %v; want %v %d %v", keys, skipped, islands, c.wantKept, c.wantSkipped, c.wantIslands)
			}
		})
	}
}

// islandStore holds a global note of island x (lesson/a), a global plain note (lesson/b) and a project note of island x
// (lesson/p), each with a body.
func islandStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := listStore(t)
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"global/lesson/a": "an island x lesson", "global/lesson/b": "a plain lesson"}, nil); err != nil {
		t.Fatal(err)
	}
	put(t, st, "webshop", map[string]string{"lesson/p": "the shop's own island x lesson"}, nil)
	if err := st.KVLink(ctx, store.GlobalProject, []store.Link{{S: "lesson/a", P: "applies_to", O: "island/x"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVLink(ctx, "webshop", []store.Link{{S: "lesson/p", P: "applies_to", O: "island/x"}}, nil); err != nil {
		t.Fatal(err)
	}
	return st
}

// A heads prefix leaves the global island note out when no follow line reaches island/x, and says so in the LOADED line
// and the headers; a follow line island/x (depth 0: no follow section) brings it back, and the dump is as it was.
func TestTheWakeLeavesOutGlobalIslandNotesItDoesNotFollow(t *testing.T) {
	st := islandStore(t)
	build := func(l List) Report {
		t.Helper()
		r, err := Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := build(List{Prefixes: []string{"lesson/ heads"}})
	if got, want := r.Loaded(), "LOADED files=0/0 lines=0 kv lesson=2 heads island-skipped=1; skipped: none"; got != want {
		t.Errorf("loaded:\n%s\nwant\n%s", got, want)
	}
	left := "; 1 island notes left out (island/x not followed: a wake follow line island/<name> brings them)"
	c := r.Content()
	if strings.Contains(c, "lesson/a:") || !strings.Contains(c, "lesson/b: a plain lesson\n") || !strings.Contains(c, "lesson/p: the shop's own island x lesson\n") ||
		!strings.Contains(c, "=== KV lesson/ (2 notes, heads only: kv_read a key with full 1 for its body before you use it"+left+")\n") {
		t.Errorf("content:\n%s", c)
	}
	if o := r.Outline(); !strings.Contains(o, "  lesson/ (2 notes, heads only: kv_read a key with full 1 for its body before you use it"+left+")\n") {
		t.Errorf("outline:\n%s", o)
	}
	r = build(List{Prefixes: []string{"lesson/ heads"}, Follows: []string{"island/x 0"}})
	if got, want := r.Loaded(), "LOADED files=0/0 lines=0 kv lesson=3 heads; skipped: none"; got != want {
		t.Errorf("followed, loaded:\n%s\nwant\n%s", got, want)
	}
	if c := r.Content(); !strings.Contains(c, "lesson/a: an island x lesson\n") || strings.Contains(c, "island notes left out") || !strings.Contains(c, "=== KV lesson/ (3 notes, heads only: kv_read a key with full 1 for its body before you use it)\n") {
		t.Errorf("followed, content:\n%s", c)
	}
}

// The recent keys leave out the same note, and the LOADED line counts it after recent=K; a follow prefix island/ brings it
// back and the LOADED line is as before.
func TestTheRecentKeysLeaveOutGlobalIslandNotesNotFollowed(t *testing.T) {
	ctx := context.Background()
	st := islandStore(t)
	all, err := st.KVReadFull(ctx, "webshop", nil, recentPrefixes, time.Time{}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	var last time.Time
	for _, k := range all {
		if c := k.Changed(); c.After(last) {
			last = c
		}
	}
	now := last.Add(time.Minute)
	keys := func(r Recent) string {
		var ks []string
		for _, n := range r.Notes {
			ks = append(ks, n.Key)
		}
		return strings.Join(ks, " ")
	}
	r := ReadRecent(ctx, RecentIn{Store: st, Project: "webshop", Minutes: 20, Now: now})
	if k := keys(r); r.Err != "" || strings.Contains(k, "lesson/a") || !strings.Contains(k, "global/lesson/b") || !strings.Contains(k, "lesson/p") || r.IslandSkipped != 1 {
		t.Fatalf("recent without the island note: %q skipped %d err %q", k, r.IslandSkipped, r.Err)
	}
	if l := (DumpIn{Recent: r}).Loaded(); !strings.Contains(l, " recent=2 island-skipped=1; skipped: ") {
		t.Errorf("loaded: %s", l)
	}
	r = ReadRecent(ctx, RecentIn{Store: st, Project: "webshop", Minutes: 20, Now: now, Follows: []string{"island/"}})
	if k := keys(r); !strings.Contains(k, "global/lesson/a") || r.IslandSkipped != 0 {
		t.Fatalf("followed: %q skipped %d", k, r.IslandSkipped)
	}
	if l := (DumpIn{Recent: r}).Loaded(); !strings.Contains(l, " recent=3; skipped: ") {
		t.Errorf("followed, loaded: %s", l)
	}
}
