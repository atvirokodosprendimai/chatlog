// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// scopeRoles is the scope role zone/ with the edge word affects, made up for these tests.
var scopeRoles = rolesOf("scope", "zone/", "scope_edge", "affects")

// scopeStore holds a global note of scope x (memo/a), a global plain note (memo/b) and a project note of scope x
// (memo/p), each with a body.
func scopeStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := listStore(t)
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"global/memo/a": "a zone x memo", "global/memo/b": "a plain memo"}, nil); err != nil {
		t.Fatal(err)
	}
	put(t, st, "webshop", map[string]string{"memo/p": "the shop's own zone x memo"}, nil)
	if err := st.KVLink(ctx, store.GlobalProject, []store.Link{{S: "memo/a", P: "affects", O: "zone/x"}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVLink(ctx, "webshop", []store.Link{{S: "memo/p", P: "affects", O: "zone/x"}}, nil); err != nil {
		t.Fatal(err)
	}
	return st
}

// A heads prefix leaves the global scope note out when no follow line starts zone/x, and says so in the LOADED line and
// the headers; a follow line zone/x (depth 0: no follow section) brings it back, and so does no scope role.
func TestTheWakeLeavesOutGlobalScopeNotesItDoesNotFollow(t *testing.T) {
	st := scopeStore(t)
	build := func(l List, in BuildIn) Report {
		t.Helper()
		in.Project, in.List, in.Home, in.Pwd, in.Now = "webshop", l, "/nohome", "/w", time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		r, err := Build(context.Background(), st, in)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := build(List{Prefixes: []string{"memo/ heads"}}, BuildIn{Roles: scopeRoles})
	if got, want := r.Loaded(), "LOADED files=0/0 lines=0 kv memo=2 heads scope-skipped=1; skipped: none"; got != want {
		t.Errorf("loaded:\n%s\nwant\n%s", got, want)
	}
	left := "; 1 scope notes left out (zone/x not followed: a wake follow line that starts the node brings them)"
	c := r.Content()
	if strings.Contains(c, "memo/a:") || !strings.Contains(c, "memo/b: a plain memo\n") || !strings.Contains(c, "memo/p: the shop's own zone x memo\n") ||
		!strings.Contains(c, "=== KV memo/ (2 notes, heads only: kv_read a key with full 1 for its body before you use it"+left+")\n") {
		t.Errorf("content:\n%s", c)
	}
	if o := r.Outline(); !strings.Contains(o, "  memo/ (2 notes, heads only: kv_read a key with full 1 for its body before you use it"+left+")\n") {
		t.Errorf("outline:\n%s", o)
	}
	for name, in := range map[string]struct {
		l  List
		in BuildIn
	}{
		"followed":      {List{Prefixes: []string{"memo/ heads"}, Follows: []string{"zone/x 0"}}, BuildIn{Roles: scopeRoles}},
		"no scope role": {List{Prefixes: []string{"memo/ heads"}}, BuildIn{}},
	} {
		r = build(in.l, in.in)
		if got, want := r.Loaded(), "LOADED files=0/0 lines=0 kv memo=3 heads; skipped: none"; got != want {
			t.Errorf("%s, loaded:\n%s\nwant\n%s", name, got, want)
		}
		if c := r.Content(); !strings.Contains(c, "memo/a: a zone x memo\n") || strings.Contains(c, "scope notes left out") || !strings.Contains(c, "=== KV memo/ (3 notes, heads only: kv_read a key with full 1 for its body before you use it)\n") {
			t.Errorf("%s, content:\n%s", name, c)
		}
	}
}

// The recent keys leave out the same note, and the LOADED line counts it after recent=K; a follow prefix zone/ brings it
// back and the LOADED line is as before.
func TestTheRecentKeysLeaveOutGlobalScopeNotesNotFollowed(t *testing.T) {
	ctx := context.Background()
	st := scopeStore(t)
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
	r := ReadRecent(ctx, RecentIn{Store: st, Project: "webshop", Minutes: 20, Now: now, Roles: scopeRoles})
	if k := keys(r); r.Err != "" || strings.Contains(k, "memo/a") || !strings.Contains(k, "global/memo/b") || !strings.Contains(k, "memo/p") || r.ScopeSkipped != 1 {
		t.Fatalf("recent without the scope note: %q skipped %d err %q", k, r.ScopeSkipped, r.Err)
	}
	if l := (DumpIn{Recent: r}).Loaded(); !strings.Contains(l, " recent=2 scope-skipped=1; skipped: ") {
		t.Errorf("loaded: %s", l)
	}
	r = ReadRecent(ctx, RecentIn{Store: st, Project: "webshop", Minutes: 20, Now: now, Follows: []string{"zone/"}, Roles: scopeRoles})
	if k := keys(r); !strings.Contains(k, "global/memo/a") || r.ScopeSkipped != 0 {
		t.Fatalf("followed: %q skipped %d", k, r.ScopeSkipped)
	}
	if l := (DumpIn{Recent: r}).Loaded(); !strings.Contains(l, " recent=3; skipped: ") {
		t.Errorf("followed, loaded: %s", l)
	}
}

// A scope note left out takes no place among the N newest keys: when the newest key is an unfollowed scope note and the
// window is empty, the part still holds N keys, and the scope note is counted as left out.
func TestTheNewestKeysCountNoScopeNoteLeftOut(t *testing.T) {
	ctx := context.Background()
	st := scopeStore(t)
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"global/memo/a": "written again, the newest"}, nil); err != nil {
		t.Fatal(err)
	}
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
	r := ReadRecent(ctx, RecentIn{Store: st, Project: "webshop", Minutes: 20, Keys: 1, Now: last.Add(time.Hour), Roles: scopeRoles})
	if r.Err != "" || len(r.Notes) != 1 || r.Notes[0].Key == "global/memo/a" || r.ScopeSkipped != 1 {
		t.Fatalf("one key, not the scope note, which is counted: %+v", r)
	}
}
