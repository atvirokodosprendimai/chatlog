// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// decideProject is the whole decision of ResolveProject (projectresolve_words.md): a name and the facts the store read
// for it in, a key or a refusal out. No store, no clock, no files.
func TestResolveProjectDecidesEveryForm(t *testing.T) {
	const keyNew = "f00d000000000000000000000000000000000001" // a new repository's root commit: no row anywhere
	paths := projectPaths{ws: "/ws", roots: []ProjectRoot{{Root: "/ws/app", Key: keyA}, {Root: "/ws/lib", Key: keyB}}}
	unknownAbs := projectPaths{roots: paths.roots}.unknown("/elsewhere/x")
	unknownRel := paths.unknown("nosuch/x")
	twoOfThem := refuse("%q names two projects", "dep/x")
	many := make([]string, knownPathsMax+3)
	for i := range many {
		many[i] = fmt.Sprintf("a%02d", i)
	}
	for _, c := range []struct {
		row, name string
		in        resolveIn // the facts; Name is set from name
		want      string
		err       error // nil, ErrRefused (and not ErrUnknownProject), or ErrUnknownProject
		says      []string
	}{
		{row: "empty", name: "  ", err: ErrRefused, says: []string{"empty"}},
		{row: "empty brackets", name: "[]", err: ErrRefused},
		{row: "all", name: "*", want: AllProjects},
		{row: "global", name: "global", want: GlobalProject},
		{row: "alias", name: "app", in: resolveIn{AliasKey: keyA}, want: keyA},
		{row: "alias spelled like hex in capitals", name: "CAFE", in: resolveIn{AliasKey: keyA}, want: keyA},
		{row: "short sha in brackets", name: "[526abcd]", in: resolveIn{Prefix: []string{keyA}}, want: keyA},
		{row: "short sha in capitals", name: "526ABCD", in: resolveIn{Prefix: []string{keyA}}, want: keyA},
		{row: "short sha of two projects", name: "526abc", in: resolveIn{Prefix: []string{keyA, keyB}}, err: ErrRefused, says: []string{"start of 2 projects"}},
		{row: "short sha of none", name: "beef", in: resolveIn{Aliases: []string{"app"}}, err: ErrUnknownProject, says: []string{`"beef"`, "app"}},
		{row: "hex word an old literal", name: "beef", in: resolveIn{Known: true}, want: "beef"},
		{row: "whole sha known", name: keyA, in: resolveIn{Known: true}, want: keyA},
		{row: "whole sha new", name: keyNew, want: keyNew},
		{row: "whole sha in capitals", name: strings.ToUpper(keyNew), want: keyNew},
		{row: "path key unknown", name: "path:/srv/x", err: ErrUnknownProject, says: []string{`"path:/srv/x"`}},
		{row: "path key known", name: "path:/srv/x", in: resolveIn{Known: true}, want: "path:/srv/x"},
		{row: "path key own", name: "path:/srv/x", in: resolveIn{Own: "path:/srv/x"}, want: "path:/srv/x"},
		{row: "hex old literal beats a short sha of two", name: "beef", in: resolveIn{Known: true, Prefix: []string{"beef" + keyNew[4:], keyA}}, want: "beef"},
		{row: "short sha with spaces in brackets", name: "[ 526abcd ]", in: resolveIn{Prefix: []string{keyA}}, want: keyA},
		{row: "absolute path known", name: "/ws/app", in: resolveIn{PathKey: keyA, PathFound: true}, want: keyA},
		{row: "absolute path sub-folder", name: "/ws/app/web", in: resolveIn{PathKey: keyA, PathFound: true}, want: keyA},
		{row: "absolute path unknown", name: "/elsewhere/x", in: resolveIn{PathErr: unknownAbs}, err: ErrUnknownProject, says: []string{"/ws/app", "/ws/lib"}},
		{row: "relative path", name: "app/web", in: resolveIn{PathKey: keyA, PathFound: true}, want: keyA},
		{row: "../P", name: "../lib", in: resolveIn{PathKey: keyB, PathFound: true}, want: keyB},
		{row: "relative path unknown", name: "nosuch/x", in: resolveIn{PathErr: unknownRel}, err: ErrUnknownProject, says: []string{"app, lib"}},
		{row: "relative path of two projects", name: "dep/x", in: resolveIn{PathErr: twoOfThem}, err: ErrRefused},
		{row: "path not found, no reason given", name: "a/b", err: ErrUnknownProject},
		{row: "old literal known", name: "oldproj", in: resolveIn{Known: true}, want: "oldproj"},
		{row: "own literal", name: "agent-x", in: resolveIn{Own: "agent-x"}, want: "agent-x"},
		{row: "own is no other word", name: "agent-y", in: resolveIn{Own: "agent-x"}, err: ErrUnknownProject},
		{row: "old literal with a slash known", name: "a/b", in: resolveIn{Known: true}, want: "a/b"},
		{row: "a root that holds the path beats a known literal", name: "app/web", in: resolveIn{Known: true, PathKey: keyA, PathFound: true}, want: keyA},
		{row: "own literal with a slash", name: "team/x", in: resolveIn{Own: "team/x", PathErr: unknownRel}, want: "team/x"},
		{row: "own literal in hex capitals", name: "CAFE", in: resolveIn{Own: "CAFE"}, want: "CAFE"},
		{row: "a short sha beats an own literal spelled the same", name: "526abcd", in: resolveIn{Own: "526abcd", Prefix: []string{keyA}}, want: keyA},
		{row: "own literal in brackets", name: "[agent-x]", in: resolveIn{Own: "agent-x"}, want: "agent-x"},
		{row: "unknown word", name: "nosuch", in: resolveIn{Aliases: []string{"app", "lib"}}, err: ErrUnknownProject,
			says: []string{`"nosuch" names no project`, "aliases: app, lib", "chatlog project ls"}},
		{row: "one letter off an alias is refused, naming the alias", name: "ap", in: resolveIn{Aliases: []string{"app"}}, err: ErrUnknownProject, says: []string{"app"}},
		{row: "unknown word, no alias at all", name: "nosuch", err: ErrUnknownProject, says: []string{"aliases: none"}},
		{row: "unknown word, many aliases", name: "nosuch", in: resolveIn{Aliases: many}, err: ErrUnknownProject, says: []string{"a19", "and 3 more"}},
	} {
		in := c.in
		in.Name = classifyProject(c.name)
		out, err := decideProject(in)
		switch {
		case c.err == nil && (err != nil || out.Key != c.want):
			t.Errorf("%s: %q -> %q %v, want %q", c.row, c.name, out.Key, err, c.want)
		case c.err != nil && !errors.Is(err, c.err):
			t.Errorf("%s: %q -> %q %v, want %v", c.row, c.name, out.Key, err, c.err)
		case c.err == ErrRefused && errors.Is(err, ErrUnknownProject):
			t.Errorf("%s: %q: %v is a plain refusal, not an unknown project", c.row, c.name, err)
		}
		for _, w := range c.says {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q: %v does not say %q", c.row, c.name, err, w)
			}
		}
		if strings.Contains(strings.Join(c.says, " "), "a19") && err != nil && strings.Contains(err.Error(), "a20") {
			t.Errorf("%s: lists more than %d: %v", c.row, knownPathsMax, err)
		}
	}
}

// classifyProject only looks at the name: no store.
func TestClassifyProjectNamesTheForm(t *testing.T) {
	for _, c := range []struct {
		name string
		want projectName
	}{
		{"", projectName{Form: formEmpty}},
		{" [ab12] ", projectName{Name: "ab12", Word: "ab12", Form: formHex}},
		{"CAFE", projectName{Name: "CAFE", Word: "cafe", Form: formHex}},
		{"abc", projectName{Name: "abc", Word: "abc", Form: formWord}},
		{"*", projectName{Name: "*", Word: "*", Form: formScope}},
		{"global", projectName{Name: "global", Word: "global", Form: formScope}},
		{strings.ToUpper(keyA), projectName{Name: strings.ToUpper(keyA), Word: keyA, Form: formKey}},
		{"path:/srv/x", projectName{Name: "path:/srv/x", Word: "path:/srv/x", Form: formKey}},
		{"/ws/app", projectName{Name: "/ws/app", Word: "/ws/app", Form: formPath}},
		{"../lib", projectName{Name: "../lib", Word: "../lib", Form: formPath}},
		{"app/web", projectName{Name: "app/web", Word: "app/web", Form: formPath}},
	} {
		if got := classifyProject(c.name); got != c.want {
			t.Errorf("%q -> %+v, want %+v", c.name, got, c.want)
		}
	}
}

// resolve takes an absolute path as it is (cleaned) and matches it against every known root, with or without a
// workspace; a relative one keeps the workspace rule. Made-up roots, no files.
func TestProjectPathsResolveTakesAnAbsolutePathAsItIs(t *testing.T) {
	const keyC = "c0c0c0c000000000000000000000000000000003"
	roots := []ProjectRoot{{Root: "/ws/app", Key: keyA}, {Root: "/ws/app/vendor/lib", Key: keyC}, {Root: "/srv/other", Key: keyB}}
	withWS, noWS := projectPaths{ws: "/ws", roots: roots}, projectPaths{roots: roots}
	for _, c := range []struct {
		row   string
		p     projectPaths
		name  string
		key   string
		sub   string
		found bool
	}{
		{"the root itself", withWS, "/ws/app", keyA, "", true},
		{"a trailing slash", withWS, "/ws/app/", keyA, "", true},
		{"a folder in it", withWS, "/ws/app/x/y", keyA, "x/y", true},
		{"dots cleaned", withWS, "/ws/app/x/../y", keyA, "y", true},
		{"the longest root wins", withWS, "/ws/app/vendor/lib/z", keyC, "z", true},
		{"a root outside the workspace", withWS, "/srv/other/sub", keyB, "sub", true},
		{"no workspace", noWS, "/srv/other", keyB, "", true},
		{"no workspace, a folder", noWS, "/ws/app/web", keyA, "web", true},
		{"a sibling with a longer name", withWS, "/ws/app2", "", "", false},
		{"cleaned out of the root", withWS, "/ws/app/../lib", "", "", false},
		{"no root holds it", noWS, "/nowhere", "", "", false},
		{"relative under the workspace", withWS, "app/web", keyA, "web", true},
		{"../ relative", withWS, "../app", keyA, "", true},
		{"relative, no workspace", noWS, "app/web", "", "", false},
		{"relative never reaches outside the workspace", withWS, "../../srv/other", "", "", false},
	} {
		key, sub, found := c.p.resolve(c.name)
		if key != c.key || sub != c.sub || found != c.found {
			t.Errorf("%s: %q -> %q %q %v, want %q %q %v", c.row, c.name, key, sub, found, c.key, c.sub, c.found)
		}
	}
	for _, c := range []struct {
		row  string
		p    projectPaths
		name string
		says []string
	}{
		{"absolute, no workspace: every root", noWS, "/nowhere/x", []string{`"/nowhere/x"`, "/srv/other", "/ws/app", "/ws/app/vendor/lib"}},
		{"absolute with a workspace: every root", withWS, "/nowhere/x", []string{"/srv/other", "/ws/app"}},
		{"relative, no workspace", noWS, "app/x", []string{"no workspace"}},
		{"relative under the workspace", withWS, "nosuch/x", []string{"/ws", "app, app/vendor/lib"}},
	} {
		err := c.p.unknown(c.name)
		if !errors.Is(err, ErrUnknownProject) || !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v wraps ErrUnknownProject and ErrRefused", c.row, err)
		}
		for _, w := range c.says {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %v does not say %q", c.row, err, w)
			}
		}
	}
}
