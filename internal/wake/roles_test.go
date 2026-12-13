// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// rolesOf resolves role notes given as name, value pairs (a text as text/<name>, value).
func rolesOf(kv ...string) system.Roles {
	var notes []system.Note
	for i := 0; i+1 < len(kv); i += 2 {
		notes = append(notes, system.Note{Key: system.Root + kv[i], Value: kv[i+1]})
	}
	return system.Resolve(system.ResolveIn{Notes: notes}).Roles
}

// A compaction reads every shelf of the wake_shelves role; a start and a clear read the first half, rounded up: the
// list's order is its weight. With no note there is no shelf.
func TestAKindReadsTheWakeShelvesInListOrder(t *testing.T) {
	three := rolesOf("wake_shelves", "zone/ memo/ log/")
	for _, c := range []struct {
		name, kind string
		roles      system.Roles
		want       []string
	}{
		{"no note: a compaction reads no shelf", Compact, system.Roles{}, nil},
		{"no note: a start reads no shelf", Start, system.Roles{}, nil},
		{"a compaction reads every shelf", Compact, three, []string{"zone/", "memo/", "log/"}},
		{"a start reads the first half, rounded up", Start, three, []string{"zone/", "memo/"}},
		{"a clear reads the first half too", Clear, three, []string{"zone/", "memo/"}},
		{"one shelf is its own half", Clear, rolesOf("wake_shelves", "zone/"), []string{"zone/"}},
	} {
		if got := weights[c.kind].shelves(c.roles); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The digest reads the shelves of its roles, and the digest notes under the hooks role's digest/.
func TestTheDigestReadsTheShelvesAndTheDigestNotesOfItsRoles(t *testing.T) {
	ctx, st := context.Background(), openStore(t)
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	put(t, st, "webshop", map[string]string{"zone/a": "zone note", "memo/b": "memo note", "log/c": "log note", "extra/d": "extra note"}, nil)
	put(t, st, store.GlobalProject, map[string]string{"cue/digest/clear/01": "extra/"}, nil)
	r := rolesOf("wake_shelves", "zone/ memo/ log/", "hooks", "cue/")
	type want struct{ has, hasnt []string }
	for _, c := range []struct {
		name string
		in   DigestIn
		want want
	}{
		{"no role note: no shelf is read", DigestIn{Kind: Clear, Project: "webshop", Now: now, Limit: 24000},
			want{[]string{"## Notes: kv_read prefixes [] (0)"}, []string{"zone note", "memo note", "extra note"}}},
		{"a compaction reads every shelf", DigestIn{Kind: Compact, Project: "webshop", Now: now, Limit: 24000, Roles: r},
			want{[]string{"zone note", "memo note", "log note", `["zone/" "memo/" "log/"]`}, []string{"extra note"}}},
		{"a clear reads the first half and its digest note", DigestIn{Kind: Clear, Project: "webshop", Now: now, Limit: 24000, Roles: r},
			want{[]string{"zone note", "memo note", "extra note"}, []string{"log note"}}},
	} {
		d, err := DigestFor(ctx, st, c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, w := range c.want.has {
			if !strings.Contains(d, w) {
				t.Errorf("%s: %q missing:\n%s", c.name, w, d)
			}
		}
		for _, w := range c.want.hasnt {
			if strings.Contains(d, w) {
				t.Errorf("%s: %q present:\n%s", c.name, w, d)
			}
		}
	}
}

// A list file's note line keys under the situations role or its global form, nothing else.
func TestANoteLineKeysUnderTheSituationsRole(t *testing.T) {
	r := rolesOf("situations", "case/")
	for _, c := range []struct {
		name, line string
		roles      system.Roles
		ok         bool
	}{
		{"the role's prefix", "note case/x on", r, true},
		{"its global form", "note global/case/x/on/1 startup", r, true},
		{"another prefix", "note situation/x on", r, false},
		{"no note: the default prefix", "note situation/x on", system.Roles{}, true},
		{"no note: another prefix", "note case/x on", system.Roles{}, false},
	} {
		_, _, err := ParseListFile(strings.NewReader(c.line+"\n"), c.roles)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v, want ok %v", c.name, err, c.ok)
		}
	}
}

// The wake list lives under the wake role: global/<wake> and the project's <wake>; the off lines and the project's head
// name it, and a project replace deletes under it.
func TestTheWakeListLivesUnderTheWakeRole(t *testing.T) {
	ctx, st := context.Background(), listStore(t)
	r := rolesOf("wake", "boot/")
	put(t, st, store.GlobalProject, map[string]string{"boot/step/01": "global step", "wake/step/02": "under the default"}, nil)
	put(t, st, "webshop", map[string]string{"boot/step/01": "off", "boot/step/03": "shop step"}, nil)
	if ListPrefixFor(r) != "global/boot/" || ProjectListPrefixFor(r) != "boot/" || ListPrefix != "global/wake/" || ProjectListPrefix != "wake/" {
		t.Fatalf("prefixes %q %q %q %q", ListPrefixFor(r), ProjectListPrefixFor(r), ListPrefix, ProjectListPrefix)
	}
	l, err := ReadList(ctx, ReadListIn{Store: st, Project: "webshop", Roles: r})
	want := Layered{Project: List{Steps: []string{"shop step"}}, Name: "webshop", Off: []Off{{Name: "step/01", Value: "global step"}}}
	if err != nil || !reflect.DeepEqual(l, want) {
		t.Fatalf("read %+v %v\nwant %+v", l, err, want)
	}
	if d, _ := ReadList(ctx, ReadListIn{Store: st}); strings.Join(d.Global.Steps, "|") != "under the default" {
		t.Fatalf("no role note reads the default: %+v", d)
	}
	rep, err := Build(ctx, st, BuildIn{Project: "webshop", Layered: &l, Home: "/nohome", Pwd: "/w", Now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Roles: r})
	if c := rep.Content(); err != nil || !strings.Contains(c, "== PROJECT webshop: this project's own boot/ keys\n=== OFF boot/step/01 (global step): project webshop turns it off (boot/step/01 = off)\n") {
		t.Fatalf("content %v:\n%s", err, c)
	}
	plan, err := PlanReplaceLayer(ctx, PlanIn{Store: st, Project: "webshop", Roles: r, Set: List{}.KeysUnder(ProjectListPrefixFor(r))})
	if err != nil || strings.Join(plan.Del, "|") != "boot/step/01|boot/step/03" {
		t.Fatalf("plan %+v %v", plan, err)
	}
}

// The line that ends a wake: a text with the done key of the situations role.
func TestTheLineThatEndsAWakeNamesTheSituationsRole(t *testing.T) {
	cr := rolesOf("situations", "case/")
	for _, c := range []struct {
		name   string
		roles  system.Roles
		groups []string
		want   string
	}{
		{"no note, no group: the general text", system.Roles{}, nil,
			"== THEN: kv_write situation/<g>/done = \"<that LOADED line>\" for the situation the reminder names; that ends the reminder\n"},
		{"the role moves the key", cr, nil,
			"== THEN: kv_write case/<g>/done = \"<that LOADED line>\" for the situation the reminder names; that ends the reminder\n"},
		{"a text note words it", rolesOf("situations", "case/", "text/wake-done-reminder", "finish: write {done_key}"), nil, "finish: write case/<g>/done\n"},
		{"each owed group", cr, []string{"a", "b"},
			"== THEN: kv_write case/a/done = \"<that LOADED line>\"; that ends the reminder\n== THEN: kv_write case/b/done = \"<that LOADED line>\"; that ends the reminder\n"},
	} {
		if got := Finish(c.roles, c.groups...); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	rep, err := Build(context.Background(), listStore(t), BuildIn{Project: "webshop", Home: "/nohome", Pwd: "/w", Now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Roles: cr})
	if err != nil || !strings.Contains(rep.Outline("a"), "kv_write case/a/done = ") {
		t.Fatalf("the outline ends with the role's key: %v", err)
	}
}

// The done write and the reminders name the situations role's keys.
func TestTheDoneKeysFollowTheSituationsRole(t *testing.T) {
	r := rolesOf("situations", "case/")
	if got := DoneSetFor(r, []string{"b", "a", "b"}, "L"); !reflect.DeepEqual(got, map[string]string{"case/a/done": "L", "case/b/done": "L"}) {
		t.Errorf("done set %v", got)
	}
	if got := DoneSet([]string{"a"}, "L"); !reflect.DeepEqual(got, map[string]string{"situation/a/done": "L"}) {
		t.Errorf("default done set %v", got)
	}
	var arms []know.Arm
	for _, g := range []string{"a", "b", "c", "d"} {
		arms = append(arms, know.Arm{Group: g, Source: "compact"})
	}
	if m := RemindersFor(r, arms, "d"); !strings.Contains(m, "kv_write case/a/done = ") || !strings.Contains(m, "kv_read prefix case/ and look for /armed") {
		t.Errorf("reminders %q", m)
	}
}

// scopeSkip leaves out a global note the scope_edge links to a scope node no follow line starts; with no scope role it
// leaves out nothing.
func TestScopeSkipLeavesOutOnlyGlobalNotesOfScopesNotFollowed(t *testing.T) {
	g := store.GlobalProject
	r := rolesOf("scope", "zone/", "scope_edge", "covers")
	toX := []store.Edge{{P: "covers", O: "zone/x"}}
	type out struct {
		kept    []string
		skipped int
		scopes  []string
	}
	for _, c := range []struct {
		name    string
		roles   system.Roles
		notes   []store.KV
		out     map[string][]store.Edge
		follows []string
		want    out
	}{
		{"no scope role: nothing is left out", system.Roles{}, []store.KV{{Key: "memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": {{P: "applies_to", O: "zone/x"}}}, nil, out{kept: []string{"memo/a"}}},
		{"a project note is kept", r, []store.KV{{Key: "memo/p", Project: "webshop"}},
			map[string][]store.Edge{"memo/p": toX}, nil, out{kept: []string{"memo/p"}}},
		{"another edge word does not scope", r, []store.KV{{Key: "memo/b", Project: g}},
			map[string][]store.Edge{"memo/b": {{P: "see_also", O: "zone/x"}}}, nil, out{kept: []string{"memo/b"}}},
		{"a global scope note, no follow: left out", r, []store.KV{{Key: "memo/a", Project: g}, {Key: "memo/b", Project: g}},
			map[string][]store.Edge{"memo/a": toX}, nil, out{[]string{"memo/b"}, 1, []string{"zone/x"}}},
		{"the edge under the bare key counts for a key read with global/", r, []store.KV{{Key: "global/memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": toX}, nil, out{nil, 1, []string{"zone/x"}}},
		{"followed by name", r, []store.KV{{Key: "memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": toX}, []string{"zone/x"}, out{kept: []string{"memo/a"}}},
		{"followed by the scope prefix", r, []store.KV{{Key: "memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": toX}, []string{"memo/", "zone/"}, out{kept: []string{"memo/a"}}},
		{"followed by a global/ spelling", r, []store.KV{{Key: "memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": toX}, []string{"global/zone/x"}, out{kept: []string{"memo/a"}}},
		{"another scope followed: left out", r, []store.KV{{Key: "memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": toX}, []string{"zone/y"}, out{nil, 1, []string{"zone/x"}}},
		{"one of two scopes followed: kept", r, []store.KV{{Key: "memo/a", Project: g}},
			map[string][]store.Edge{"memo/a": {{P: "covers", O: "zone/x"}, {P: "covers", O: "global/zone/y"}}}, []string{"zone/y"}, out{kept: []string{"memo/a"}}},
		{"the nodes of the notes left out, sorted, each once", r, []store.KV{{Key: "memo/a", Project: g}, {Key: "memo/c", Project: g}, {Key: "memo/d", Project: g}},
			map[string][]store.Edge{"memo/a": {{P: "covers", O: "zone/y/sub"}}, "memo/c": toX, "memo/d": {{P: "covers", O: "zone/y"}}}, nil,
			out{nil, 3, []string{"zone/x", "zone/y"}}},
	} {
		kept, skipped, scopes := scopeSkip(c.notes, c.out, c.follows, c.roles)
		var got out
		for _, n := range kept {
			got.kept = append(got.kept, n.Key)
		}
		got.skipped, got.scopes = skipped, scopes
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
