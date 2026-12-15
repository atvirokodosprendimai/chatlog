// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
	"testing"
)

// Made-up keys: a whole sha is 40 hex digits.
var (
	keyA = "526abcd" + strings.Repeat("0", 31) + "a1"
	keyB = "b0b0b0b" + strings.Repeat("0", 31) + "b2"
	keyC = "c0c0c0c" + strings.Repeat("0", 31) + "c3"
	keyN = "f00d000" + strings.Repeat("0", 31) + "d4" // a new repository's root commit: no row anywhere
)

func names(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("a%02d", i)
	}
	return out
}

func TestProjectIsSha(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want bool
	}{
		{"a whole sha", keyA, true},
		{"a sha-256 root", keyA + strings.Repeat("e", 24), true},
		{"39 digits", keyA[:39], false},
		{"41 digits", keyA + "e", false},
		{"capitals", strings.ToUpper(keyA), false},
		{"a path key", "path:/srv/x", false},
		{"empty", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectIsSha(c.in); got != c.want {
				t.Errorf("ProjectIsSha(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestProjectClassify(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectClassifyIn
		want ProjectClassifyOut
	}{
		{"empty", ProjectClassifyIn{}, ProjectClassifyOut{Form: ProjectFormEmpty}},
		{"empty brackets", ProjectClassifyIn{Name: "[]"}, ProjectClassifyOut{Form: ProjectFormEmpty}},
		{"short sha in spaced brackets", ProjectClassifyIn{Name: " [ab12] "}, ProjectClassifyOut{Name: "ab12", Word: "ab12", Form: ProjectFormHex}},
		{"short sha in capitals", ProjectClassifyIn{Name: "CAFE"}, ProjectClassifyOut{Name: "CAFE", Word: "cafe", Form: ProjectFormHex}},
		{"a word", ProjectClassifyIn{Name: "abc"}, ProjectClassifyOut{Name: "abc", Word: "abc", Form: ProjectFormWord}},
		{"hex too short is a word", ProjectClassifyIn{Name: "ab1"}, ProjectClassifyOut{Name: "ab1", Word: "ab1", Form: ProjectFormWord}},
		{"all", ProjectClassifyIn{Name: "*"}, ProjectClassifyOut{Name: "*", Word: "*", Form: ProjectFormScope}},
		{"global", ProjectClassifyIn{Name: "global"}, ProjectClassifyOut{Name: "global", Word: "global", Form: ProjectFormScope}},
		{"whole sha in capitals", ProjectClassifyIn{Name: strings.ToUpper(keyA)}, ProjectClassifyOut{Name: strings.ToUpper(keyA), Word: keyA, Form: ProjectFormKey}},
		{"path key", ProjectClassifyIn{Name: "path:/srv/x"}, ProjectClassifyOut{Name: "path:/srv/x", Word: "path:/srv/x", Form: ProjectFormKey}},
		{"absolute path", ProjectClassifyIn{Name: "/ws/app"}, ProjectClassifyOut{Name: "/ws/app", Word: "/ws/app", Form: ProjectFormPath}},
		{"../P", ProjectClassifyIn{Name: "../lib"}, ProjectClassifyOut{Name: "../lib", Word: "../lib", Form: ProjectFormPath}},
		{"relative path", ProjectClassifyIn{Name: "app/web"}, ProjectClassifyOut{Name: "app/web", Word: "app/web", Form: ProjectFormPath}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectClassify(c.in); got != c.want {
				t.Errorf("ProjectClassify(%q) = %+v, want %+v", c.in.Name, got, c.want)
			}
		})
	}
}

// ProjectDecide is the whole decision of ResolveProject (projectresolve_words.md): a name and the facts the store read
// for it in, a key or a refusal out. No store, no clock, no files.
func TestProjectDecide(t *testing.T) {
	type want struct {
		Key     string
		Verdict ProjectVerdict
		Says    []string // what the refusal text holds
		NoMore  string   // a text the refusal must not hold
	}
	for _, c := range []struct {
		name  string
		typed string
		in    ProjectDecideIn // the facts; Name is set from typed
		want  want
	}{
		{name: "empty", typed: "  ", want: want{Verdict: ProjectRefused, Says: []string{"empty"}}},
		{name: "empty brackets", typed: "[]", want: want{Verdict: ProjectRefused}},
		{name: "all", typed: "*", want: want{Key: "*"}},
		{name: "global", typed: "global", want: want{Key: "global"}},
		{name: "alias", typed: "app", in: ProjectDecideIn{AliasKey: keyA}, want: want{Key: keyA}},
		{name: "alias spelled like hex in capitals", typed: "CAFE", in: ProjectDecideIn{AliasKey: keyA}, want: want{Key: keyA}},
		{name: "short sha in brackets", typed: "[526abcd]", in: ProjectDecideIn{Prefix: []string{keyA}}, want: want{Key: keyA}},
		{name: "short sha in capitals", typed: "526ABCD", in: ProjectDecideIn{Prefix: []string{keyA}}, want: want{Key: keyA}},
		{name: "short sha with spaces in brackets", typed: "[ 526abcd ]", in: ProjectDecideIn{Prefix: []string{keyA}}, want: want{Key: keyA}},
		{name: "short sha of two projects", typed: "526abc", in: ProjectDecideIn{Prefix: []string{keyA, keyB}}, want: want{Verdict: ProjectRefused, Says: []string{"start of 2 projects"}}},
		{name: "short sha of none", typed: "beef", in: ProjectDecideIn{Aliases: []string{"app"}}, want: want{Verdict: ProjectUnknown, Says: []string{`"beef"`, "app"}}},
		{name: "hex word an old literal", typed: "beef", in: ProjectDecideIn{Known: true}, want: want{Key: "beef"}},
		{name: "hex old literal beats a short sha of two", typed: "beef", in: ProjectDecideIn{Known: true, Prefix: []string{"beef" + keyN[4:], keyA}}, want: want{Key: "beef"}},
		{name: "whole sha known", typed: keyA, in: ProjectDecideIn{Known: true}, want: want{Key: keyA}},
		{name: "whole sha new", typed: keyN, want: want{Key: keyN}},
		{name: "whole sha in capitals", typed: strings.ToUpper(keyN), want: want{Key: keyN}},
		{name: "path key unknown", typed: "path:/srv/x", want: want{Verdict: ProjectUnknown, Says: []string{`"path:/srv/x"`}}},
		{name: "path key known", typed: "path:/srv/x", in: ProjectDecideIn{Known: true}, want: want{Key: "path:/srv/x"}},
		{name: "path key own", typed: "path:/srv/x", in: ProjectDecideIn{Own: "path:/srv/x"}, want: want{Key: "path:/srv/x"}},
		{name: "absolute path known", typed: "/ws/app", in: ProjectDecideIn{PathKey: keyA, PathFound: true}, want: want{Key: keyA}},
		{name: "absolute path sub-folder", typed: "/ws/app/web", in: ProjectDecideIn{PathKey: keyA, PathFound: true}, want: want{Key: keyA}},
		{name: "relative path", typed: "app/web", in: ProjectDecideIn{PathKey: keyA, PathFound: true}, want: want{Key: keyA}},
		{name: "../P", typed: "../lib", in: ProjectDecideIn{PathKey: keyB, PathFound: true}, want: want{Key: keyB}},
		{name: "path refused by its lookup", typed: "nosuch/x", in: ProjectDecideIn{PathFailed: true}, want: want{Verdict: ProjectPathFailed}},
		{name: "path not found, no reason given", typed: "a/b", want: want{Verdict: ProjectUnknown, Says: []string{`"a/b" is a path`}}},
		{name: "old literal known", typed: "oldproj", in: ProjectDecideIn{Known: true}, want: want{Key: "oldproj"}},
		{name: "own literal", typed: "agent-x", in: ProjectDecideIn{Own: "agent-x"}, want: want{Key: "agent-x"}},
		{name: "own is no other word", typed: "agent-y", in: ProjectDecideIn{Own: "agent-x"}, want: want{Verdict: ProjectUnknown}},
		{name: "old literal with a slash known", typed: "a/b", in: ProjectDecideIn{Known: true}, want: want{Key: "a/b"}},
		{name: "a root that holds the path beats a known literal", typed: "app/web", in: ProjectDecideIn{Known: true, PathKey: keyA, PathFound: true}, want: want{Key: keyA}},
		{name: "own literal with a slash", typed: "team/x", in: ProjectDecideIn{Own: "team/x", PathFailed: true}, want: want{Key: "team/x"}},
		{name: "own literal in hex capitals", typed: "CAFE", in: ProjectDecideIn{Own: "CAFE"}, want: want{Key: "CAFE"}},
		{name: "a short sha beats an own literal spelled the same", typed: "526abcd", in: ProjectDecideIn{Own: "526abcd", Prefix: []string{keyA}}, want: want{Key: keyA}},
		{name: "own literal in brackets", typed: "[agent-x]", in: ProjectDecideIn{Own: "agent-x"}, want: want{Key: "agent-x"}},
		{name: "unknown word", typed: "nosuch", in: ProjectDecideIn{Aliases: []string{"app", "lib"}},
			want: want{Verdict: ProjectUnknown, Says: []string{`"nosuch" names no project`, "aliases: app, lib", "chatlog project ls"}}},
		{name: "one letter off an alias is refused, naming the alias", typed: "ap", in: ProjectDecideIn{Aliases: []string{"app"}}, want: want{Verdict: ProjectUnknown, Says: []string{"app"}}},
		{name: "unknown word, no alias at all", typed: "nosuch", want: want{Verdict: ProjectUnknown, Says: []string{"aliases: none"}}},
		{name: "unknown word, many aliases", typed: "nosuch", in: ProjectDecideIn{Aliases: names(23)}, want: want{Verdict: ProjectUnknown, Says: []string{"a19", "and 3 more"}, NoMore: "a20"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := c.in
			in.Name = ProjectClassify(ProjectClassifyIn{Name: c.typed})
			out := ProjectDecide(in)
			if out.Key != c.want.Key || out.Verdict != c.want.Verdict {
				t.Errorf("%q -> key %q verdict %d (%s), want key %q verdict %d", c.typed, out.Key, out.Verdict, out.Msg, c.want.Key, c.want.Verdict)
			}
			for _, w := range c.want.Says {
				if !strings.Contains(out.Msg, w) {
					t.Errorf("%q: %q does not say %q", c.typed, out.Msg, w)
				}
			}
			if c.want.NoMore != "" && strings.Contains(out.Msg, c.want.NoMore) {
				t.Errorf("%q: %q lists more than %d", c.typed, out.Msg, ProjectListMax)
			}
		})
	}
}

func TestProjectListCapped(t *testing.T) {
	for _, c := range []struct {
		name string
		in   []string
		want string
	}{
		{"none", nil, ""},
		{"two", []string{"a", "b"}, "a, b"},
		{"exactly the cap", names(20), strings.Join(names(20), ", ")},
		{"past the cap", names(23), strings.Join(names(20), ", ") + " and 3 more"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectListCapped(c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestProjectAlias(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectAliasIn
		want ProjectAliasOut
	}{
		{"a folder name", ProjectAliasIn{Name: "My-App_2"}, ProjectAliasOut{Valid: true}},
		{"empty", ProjectAliasIn{}, ProjectAliasOut{}},
		{"a space", ProjectAliasIn{Name: "a b"}, ProjectAliasOut{}},
		{"a short sha", ProjectAliasIn{Name: "beef"}, ProjectAliasOut{}},
		{"the global scope", ProjectAliasIn{Name: "global"}, ProjectAliasOut{}},
		{"a path key", ProjectAliasIn{Name: "path:x"}, ProjectAliasOut{}},
		{"a slash", ProjectAliasIn{Name: "x/y"}, ProjectAliasOut{}},
		{"brackets", ProjectAliasIn{Name: "[x]"}, ProjectAliasOut{}},
		{"a star", ProjectAliasIn{Name: "a*"}, ProjectAliasOut{}},
		{"64 characters", ProjectAliasIn{Name: strings.Repeat("z", 64)}, ProjectAliasOut{Valid: true}},
		{"65 characters", ProjectAliasIn{Name: strings.Repeat("z", 65)}, ProjectAliasOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectAlias(c.in); got != c.want {
				t.Errorf("ProjectAlias(%q) = %+v, want %+v", c.in.Name, got, c.want)
			}
		})
	}
}

func TestProjectPick(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectPickIn
		want ProjectPickOut
	}{
		{"a folder only", ProjectPickIn{ByPath: true, PathKey: keyA}, ProjectPickOut{Kind: ProjectPickPath}},
		{"a name only", ProjectPickIn{ByName: true, OldKey: keyA}, ProjectPickOut{Kind: ProjectPickName}},
		{"both on one project agree", ProjectPickIn{ByPath: true, ByName: true, PathKey: keyA, OldKey: keyA}, ProjectPickOut{Kind: ProjectPickPath}},
		{"both on two projects are refused, naming both", ProjectPickIn{Name: "dep/x", Ws: "/ws", ByPath: true, ByName: true, PathKey: keyA, OldKey: keyB, PathShort: "[526abcd]", OldShort: "[b0b0b0b]"},
			ProjectPickOut{Kind: ProjectPickTwo, Msg: `"dep/x" names two projects: [b0b0b0b] by its name, [526abcd] by the folder under the workspace /ws; say ../dep/x for the folder, or the other's sha`}},
		{"nothing, with a subfolder", ProjectPickIn{Rest: "x"}, ProjectPickOut{Kind: ProjectPickUnknown}},
		{"nothing, a bare word", ProjectPickIn{}, ProjectPickOut{Kind: ProjectPickBare}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ProjectPick(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestProjectOProject(t *testing.T) {
	for _, c := range []struct {
		name     string
		stored   string
		key, sub string
		joined   string // ProjectJoinO of the split parts
	}{
		{"a key alone", keyA, keyA, "", keyA},
		{"a key and a subfolder", keyA + "/web/x", keyA, "web/x", keyA + "/web/x"},
		{"a key and an empty subfolder", keyA + "/", keyA, "", keyA},
		{"a path key keeps its slashes", "path:/srv/x", "path:/srv/x", "", "path:/srv/x"},
		{"an old name with a slash", "app/web", "app/web", "", "app/web"},
		{"empty", "", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			key, sub := ProjectSplitO(c.stored)
			if key != c.key || sub != c.sub {
				t.Errorf("ProjectSplitO(%q) = %q, %q; want %q, %q", c.stored, key, sub, c.key, c.sub)
			}
			if got := ProjectJoinO(key, sub); got != c.joined {
				t.Errorf("ProjectJoinO(%q, %q) = %q, want %q", key, sub, got, c.joined)
			}
		})
	}
}
