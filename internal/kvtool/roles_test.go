// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// rolesOf resolves made-up role notes (role name -> value) as a store holding them would.
func rolesOf(t *testing.T, set map[string]string) system.Roles {
	t.Helper()
	var notes []system.Note
	for k, v := range set {
		notes = append(notes, system.Note{Key: system.Root + k, Value: v})
	}
	out := system.Resolve(system.ResolveIn{Notes: notes})
	if len(out.Warnings) != 0 {
		t.Fatalf("roles %v: %v", set, out.Warnings)
	}
	return out.Roles
}

// dateSuffix is a made-up stem suffix: a 4-digit time with an optional letter, or a date.
const dateSuffix = `-(?:[0-9]{4}[a-z]?|[0-9]{4}-[0-9]{2}-[0-9]{2})$`

// setupRoles is a made-up setup the older tests of this package run under: the prefixes they write, three folders of
// state never linked, a repeat word and the date suffix.
func setupRoles(t *testing.T) system.Roles {
	return rolesOf(t, map[string]string{"autolink": "rule/ known/ lesson/ fact/ tool/ lib/ task/", "link_never": "now/ waits/ todo/",
		"repeat_word": "again", "stem_suffix": dateSuffix})
}

// Find reads the repeat word, the never-linked prefixes, the stem suffix and the superseded word from its roles; with
// none it reads the defaults: the repeat word "repeats", no never, no stem suffix, "SUPERSEDED".
func TestFindReadsItsRoles(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	l := func(s, p, o, rule string) Found { return Found{store.Link{S: s, P: p, O: o}, rule} }
	type in struct {
		roles map[string]string
		notes []store.KV
	}
	class := []store.KV{{Key: "memo/a", Value: "x"}, {Key: "memo/b", Value: "y"}}
	for _, c := range []struct {
		name string
		in   in
		want []Found
	}{
		{"default repeat word", in{nil, append([]store.KV{{Key: "zone/k", Value: "repeats: memo/a memo/b"}}, class...)},
			[]Found{l("zone/k", "see_also", "memo/a", RuleNamed), l("zone/k", "see_also", "memo/b", RuleNamed), l("memo/a", "see_also", "memo/b", RuleRepeats)}},
		{"a made-up repeat word", in{map[string]string{"repeat_word": "again"}, append([]store.KV{{Key: "zone/k", Value: "Again: memo/a memo/b"}}, class...)},
			[]Found{l("zone/k", "see_also", "memo/a", RuleNamed), l("zone/k", "see_also", "memo/b", RuleNamed), l("memo/a", "see_also", "memo/b", RuleRepeats)}},
		{"the default word is no repeat word when another is set", in{map[string]string{"repeat_word": "again"}, append([]store.KV{{Key: "zone/k", Value: "repeats: memo/a memo/b"}}, class...)},
			[]Found{l("zone/k", "see_also", "memo/a", RuleNamed), l("zone/k", "see_also", "memo/b", RuleNamed)}},
		{"repeat word none: the rule is off", in{map[string]string{"repeat_word": "-"}, append([]store.KV{{Key: "zone/k", Value: "repeats: memo/a memo/b"}}, class...)},
			[]Found{l("zone/k", "see_also", "memo/a", RuleNamed), l("zone/k", "see_also", "memo/b", RuleNamed)}},
		{"no never by default", in{nil, []store.KV{{Key: "memo/a", Value: "see zone/x"}, {Key: "zone/x", Value: "s"}}},
			[]Found{l("memo/a", "see_also", "zone/x", RuleNamed)}},
		{"never an edge into link_never", in{map[string]string{"link_never": "zone/"}, []store.KV{{Key: "memo/a", Value: "see zone/x"}, {Key: "zone/x", Value: "s"}}},
			nil},
		{"no stem suffix by default: no family", in{nil, []store.KV{{Key: "memo/x-v1", Value: "a", Time: t0}, {Key: "memo/x-v2", Value: "b", Time: t0.Add(time.Hour)}}},
			nil},
		{"a made-up stem suffix makes a family", in{map[string]string{"stem_suffix": `-v[0-9]+$`}, []store.KV{{Key: "memo/x-v1", Value: "a", Time: t0}, {Key: "memo/x-v2", Value: "b", Time: t0.Add(time.Hour)}}},
			[]Found{l("memo/x-v1", "see_also", "memo/x-v2", RuleFamily)}},
		{"a link_never folder makes no family", in{map[string]string{"stem_suffix": `-v[0-9]+$`, "link_never": "memo/"}, []store.KV{{Key: "memo/x-v1", Value: "a", Time: t0}, {Key: "memo/x-v2", Value: "b", Time: t0.Add(time.Hour)}}},
			nil},
		{"a made-up superseded word", in{map[string]string{"superseded_word": "OLD"}, []store.KV{{Key: "zone/a", Value: "OLD, see memo/b"}, {Key: "memo/b", Value: "b"}}},
			[]Found{l("memo/b", "supersedes", "zone/a", RuleNamed)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Find(FindIn{Notes: c.in.notes, Roles: rolesOf(t, c.in.roles)})
			if !slices.Equal(got.Links, c.want) {
				t.Fatalf("got %v\nwant %v", got.Links, c.want)
			}
		})
	}
}

// Autolink reads the autolink role's prefixes when none are named; with no role and none named it reads no note (not
// every note); named prefixes win over the role.
func TestAutolinkReadsTheAutolinkPrefixes(t *testing.T) {
	ex, err := ReadExport(strings.NewReader(`[{"key":"zone/a","value":"see memo/b"},{"key":"memo/b","value":"b"},{"key":"other/c","value":"see memo/b"}]`))
	if err != nil {
		t.Fatal(err)
	}
	type in struct {
		roles    map[string]string
		prefixes []string
	}
	for _, c := range []struct {
		in   in
		want int
	}{
		{in{nil, nil}, 0},
		{in{map[string]string{"autolink": "zone/ memo/"}, nil}, 2},
		{in{map[string]string{"autolink": "zone/ memo/"}, []string{"other/"}}, 1},
		{in{nil, []string{"other/", "memo/"}}, 2},
	} {
		out, err := Autolink(context.Background(), AutolinkIn{Store: ex, Dry: true, Prefixes: c.in.prefixes, Roles: rolesOf(t, c.in.roles), Out: &bytes.Buffer{}})
		if err != nil || out.Found.Keys != c.want {
			t.Errorf("%+v: keys %d, want %d (%v)", c.in, out.Found.Keys, c.want, err)
		}
	}
}

// --similar's default prefixes are the autolink role's less link_never; none by default.
func TestSimilarDefaultIsAutolinkLessNever(t *testing.T) {
	for _, c := range []struct {
		in   map[string]string
		want []string
	}{
		{nil, nil},
		{map[string]string{"autolink": "zone/ memo/ tmp/"}, []string{"zone/", "memo/", "tmp/"}},
		{map[string]string{"autolink": "zone/ memo/ tmp/", "link_never": "tmp/"}, []string{"zone/", "memo/"}},
	} {
		if got := SimilarDefault(rolesOf(t, c.in)); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
}

// Dangle finds a gone key's family by the stem suffix role and repoints nothing into link_never.
func TestDangleReadsItsRoles(t *testing.T) {
	e := func(s, p, o string) store.Link { return store.Link{S: s, P: p, O: o} }
	live := map[string]int64{"memo/a": 1, "memo/x-v2": 2, "zone/n": 3}
	edges := []store.Link{e("memo/a", "see_also", "memo/x-v1"), e("memo/a", "see_also", "global/zone/n")}
	for _, c := range []struct {
		in   map[string]string
		want []DanglingFix
	}{
		{nil, []DanglingFix{{edges[0], FixDelete, store.Link{}, WhyGone}, {edges[1], FixRepoint, e("memo/a", "see_also", "zone/n"), WhyGlobal}}},
		{map[string]string{"stem_suffix": `-v[0-9]+$`, "link_never": "zone/"},
			[]DanglingFix{{edges[0], FixRepoint, e("memo/a", "see_also", "memo/x-v2"), WhyFamily}, {edges[1], FixDelete, store.Link{}, WhyGone}}},
	} {
		if got := Dangle(DangleIn{Live: live, Edges: edges, Roles: rolesOf(t, c.in)}); !slices.Equal(got, c.want) {
			t.Errorf("%v:\n%v\nwant\n%v", c.in, got, c.want)
		}
	}
}
