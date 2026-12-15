// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var (
	sha40 = strings.Repeat("526abcd", 6)[:40]
	sha64 = strings.Repeat("a", 64)
)

func check(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v, want %+v", name, got, want)
	}
}

func TestShort(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ShortIn
		want ShortOut
	}{
		{"a sha is cut to seven", ShortIn{sha40}, ShortOut{"[526abcd]"}},
		{"a long sha too", ShortIn{sha64}, ShortOut{"[aaaaaaa]"}},
		{"a path key stays", ShortIn{"path:/u/x"}, ShortOut{"path:/u/x"}},
		{"a name stays", ShortIn{"webshop"}, ShortOut{"webshop"}},
		{"39 hex is no sha", ShortIn{sha40[:39]}, ShortOut{sha40[:39]}},
		{"empty", ShortIn{""}, ShortOut{""}},
	} {
		check(t, c.name, Short(c.in), c.want)
	}
}

func TestIsSha(t *testing.T) {
	for _, c := range []struct {
		name string
		in   IsShaIn
		want IsShaOut
	}{
		{"40 hex", IsShaIn{sha40}, IsShaOut{true}},
		{"64 hex", IsShaIn{sha64}, IsShaOut{true}},
		{"41 hex", IsShaIn{sha40 + "a"}, IsShaOut{false}},
		{"upper case", IsShaIn{strings.ToUpper(sha40)}, IsShaOut{false}},
		{"a newline after it", IsShaIn{sha40 + "\n"}, IsShaOut{false}},
		{"a name", IsShaIn{"webshop"}, IsShaOut{false}},
	} {
		check(t, c.name, IsSha(c.in), c.want)
	}
}

func TestOverride(t *testing.T) {
	for _, c := range []struct {
		name string
		in   OverrideIn
		want OverrideOut
	}{
		{"unset", OverrideIn{""}, OverrideOut{}},
		{"blank", OverrideIn{" \t "}, OverrideOut{}},
		{"trimmed and left for the store", OverrideIn{" example-alt "}, OverrideOut{true, ID{Key: "example-alt", Name: "example-alt", Env: true}}},
		{"a short sha as given", OverrideIn{"526abcd"}, OverrideOut{true, ID{Key: "526abcd", Name: "526abcd", Env: true}}},
	} {
		check(t, c.name, Override(c.in), c.want)
	}
}

func TestOrigin(t *testing.T) {
	for _, c := range []struct {
		name string
		in   OriginIn
		want OriginOut
	}{
		{"no directory", OriginIn{""}, OriginOut{true, ID{Key: "unknown", Name: "unknown"}}},
		{"a directory", OriginIn{"/ws/a"}, OriginOut{}},
	} {
		check(t, c.name, Origin(c.in), c.want)
	}
}

func TestAncestors(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AncestorsIn
		want AncestorsOut
	}{
		{"nested", AncestorsIn{"/a/b/c"}, AncestorsOut{"/a/b/c", []string{"/a/b/c", "/a/b", "/a", "/"}}},
		{"the top", AncestorsIn{"/"}, AncestorsOut{"/", []string{"/"}}},
		{"cleaned", AncestorsIn{"/no/such/../such/dir/"}, AncestorsOut{"/no/such/dir", []string{"/no/such/dir", "/no/such", "/no", "/"}}},
		{"relative", AncestorsIn{"a/b"}, AncestorsOut{"a/b", []string{"a/b", "a", "."}}},
		{"empty is the dot", AncestorsIn{""}, AncestorsOut{".", []string{"."}}},
	} {
		check(t, c.name, Ancestors(c.in), c.want)
	}
}

func TestNamed(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NamedIn
		want NamedOut
	}{
		{"a folder", NamedIn{"/ws/notes"}, NamedOut{ID{Key: "path:/ws/notes", Name: "notes", Root: "/ws/notes"}}},
		{"a gone directory", NamedIn{"/no/such/dir/at/all"}, NamedOut{ID{Key: "path:/no/such/dir/at/all", Name: "all", Root: "/no/such/dir/at/all"}}},
		{"the top", NamedIn{"/"}, NamedOut{ID{Key: "path:/", Name: "/", Root: "/"}}},
	} {
		check(t, c.name, Named(c.in), c.want)
	}
}

func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PlanIn
		want PlanOut
	}{
		{"nothing known: ask git", PlanIn{Root: "/ws/a"}, PlanOut{"path:/ws/a", SourceGit}},
		{"the cache wins over the memo", PlanIn{Root: "/ws/a", CacheKey: "c", CacheOK: true, MemoKey: "m", MemoOK: true}, PlanOut{"c", SourceCache}},
		{"the cache wins over a recent failure", PlanIn{Root: "/ws/a", CacheKey: "c", CacheOK: true, Failed: true}, PlanOut{"c", SourceCache}},
		{"an empty cached key still counts as held", PlanIn{Root: "/ws/a", CacheOK: true}, PlanOut{"", SourceCache}},
		{"the memo", PlanIn{Root: "/ws/a", MemoKey: "m", MemoOK: true}, PlanOut{"m", SourceMemo}},
		{"the memo wins over a recent failure", PlanIn{Root: "/ws/a", MemoKey: "m", MemoOK: true, Failed: true}, PlanOut{"m", SourceMemo}},
		{"a failure a moment ago: not again", PlanIn{Root: "/ws/a", Failed: true, FailedFor: 59 * time.Second}, PlanOut{"path:/ws/a", SourceFailed}},
		{"a failure a minute ago: ask again", PlanIn{Root: "/ws/a", Failed: true, FailedFor: time.Minute}, PlanOut{"path:/ws/a", SourceGit}},
	} {
		check(t, c.name, Plan(c.in), c.want)
	}
}

func TestRootCommit(t *testing.T) {
	other := strings.Repeat("0", 40)
	for _, c := range []struct {
		name string
		in   RootCommitIn
		want RootCommitOut
	}{
		{"one root", RootCommitIn{sha40 + "\n"}, RootCommitOut{sha40, true}},
		{"several roots: the first", RootCommitIn{sha40 + "\n" + other + "\n"}, RootCommitOut{sha40, true}},
		{"a 64 hex root", RootCommitIn{sha64 + "\n"}, RootCommitOut{sha64, true}},
		{"surrounding space", RootCommitIn{"\n " + sha40 + " \n"}, RootCommitOut{sha40, true}},
		{"no output", RootCommitIn{""}, RootCommitOut{}},
		{"not a sha", RootCommitIn{"fatal: bad revision\n"}, RootCommitOut{}},
	} {
		check(t, c.name, RootCommit(c.in), c.want)
	}
}

func TestSettleAsk(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SettleAskIn
		want SettleAskOut
	}{
		{"a rooted id with a cache", SettleAskIn{ID{Key: sha40, Root: "/ws/a"}, true}, SettleAskOut{true}},
		{"an override", SettleAskIn{ID{Key: "x", Root: "/ws/a", Env: true}, true}, SettleAskOut{false}},
		{"no root", SettleAskIn{ID{Key: sha40}, true}, SettleAskOut{false}},
		{"no cache", SettleAskIn{ID{Key: sha40, Root: "/ws/a"}, false}, SettleAskOut{false}},
	} {
		check(t, c.name, SettleAsk(c.in), c.want)
	}
}

func TestSettle(t *testing.T) {
	git, older := strings.Repeat("7", 40), strings.Repeat("0", 40)
	for _, c := range []struct {
		name string
		in   SettleIn
		want SettleOut
	}{
		{"cached root", SettleIn{ID{Key: git, Root: "/ws/a"}, true, older, true}, SettleOut{ID{Key: older, Root: "/ws/a"}}},
		{"path key, cached", SettleIn{ID{Key: "path:/ws/a", Root: "/ws/a"}, true, older, true}, SettleOut{ID{Key: older, Root: "/ws/a"}}},
		{"root not cached", SettleIn{ID{Key: git, Root: "/ws/b"}, true, "", false}, SettleOut{ID{Key: git, Root: "/ws/b"}}},
		{"override", SettleIn{ID{Key: "webshop", Name: "webshop", Root: "/ws/a", Env: true}, true, older, true}, SettleOut{ID{Key: "webshop", Name: "webshop", Root: "/ws/a", Env: true}}},
		{"no root", SettleIn{ID{Key: git}, true, older, true}, SettleOut{ID{Key: git}}},
		{"empty cached key", SettleIn{ID{Key: git, Root: "/ws/e"}, true, "", true}, SettleOut{ID{Key: git, Root: "/ws/e"}}},
		{"nil cache", SettleIn{ID{Key: git, Root: "/ws/a"}, false, older, true}, SettleOut{ID{Key: git, Root: "/ws/a"}}},
	} {
		check(t, c.name, Settle(c.in), c.want)
	}
}
