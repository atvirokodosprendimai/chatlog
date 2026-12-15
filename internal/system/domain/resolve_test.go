// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// resolveWant is what a Resolve of the notes must give: the value (and, where named, the source) of the roles named,
// the number of warnings, and a text one warning must hold.
type resolveWant struct {
	values   map[string]string
	sources  map[string]string
	warns    int
	warnHave string
}

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ResolveIn
		want resolveWant
	}{
		{"no note reads every default", ResolveIn{},
			resolveWant{values: map[string]string{"hooks": "hook/", "wake": "wake/"}, sources: map[string]string{"hooks": FromDefault}}},
		{"a note of the right kind is the value, a bad one the default, an unknown role warns",
			ResolveIn{Notes: []Note{
				{Key: "system/hooks", Value: "hk/"},
				{Key: "system/stale", Value: "zz/ yy/"},
				{Key: "system/stale_after", Value: "2d"},
				{Key: "system/cursor", Value: "no-slash"},
				{Key: "system/nosuch", Value: "x/"},
				{Key: "other/key", Value: "ignored"},
			}},
			resolveWant{
				values: map[string]string{"hooks": "hk/", "stale": "zz/ yy/", "wake": "wake/", "cursor": "cursor/", "stale_after": "2d"},
				sources: map[string]string{
					"hooks":  FromNote,
					"stale":  FromNote,
					"wake":   FromDefault,
					"cursor": "default (invalid note: prefix \"no-slash\" does not end in /)",
				},
				warns:    2,
				warnHave: "system/nosuch: no such role",
			}},
		{"two roles on one prefix: the earlier keeps it, the later reads its default, an optional one with the same default reads none",
			ResolveIn{Notes: []Note{
				{Key: "system/hooks", Value: "same/"},
				{Key: "system/wake", Value: "same/"},
				{Key: "system/tools", Value: "hook/"},
				{Key: "system/scope", Value: "same/"},
			}},
			resolveWant{values: map[string]string{"hooks": "same/", "wake": "wake/", "scope": None, "tools": "hook/"}, warns: 2}},
		{"a note never leaves a required role with none",
			ResolveIn{Notes: []Note{{Key: "system/hooks", Value: "wake/"}}},
			resolveWant{values: map[string]string{"hooks": "hook/", "wake": "wake/"}, warns: 1}},
		{"a key given twice warns and the last is read",
			ResolveIn{Notes: []Note{{Key: "system/cursor", Value: "a/"}, {Key: "system/cursor", Value: "b/"}}},
			resolveWant{values: map[string]string{"cursor": "b/"}, warns: 1}},
		{"two required roles swap their prefixes",
			ResolveIn{Notes: []Note{{Key: "system/hooks", Value: "wake/"}, {Key: "system/wake", Value: "hook/"}}},
			resolveWant{values: map[string]string{"hooks": "wake/", "wake": "hook/"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := Resolve(c.in)
			for role, want := range c.want.values {
				if got := out.Roles.Value(role); got != want {
					t.Errorf("%s = %q, want %q", role, got, want)
				}
			}
			for role, want := range c.want.sources {
				if got := out.Roles.Values[role].Source; got != want {
					t.Errorf("%s source = %q, want %q", role, got, want)
				}
			}
			if len(out.Warnings) != c.want.warns {
				t.Errorf("warnings = %q, want %d", out.Warnings, c.want.warns)
			}
			if !strings.Contains(strings.Join(out.Warnings, "\n"), c.want.warnHave) {
				t.Errorf("warnings = %q, want one holding %q", out.Warnings, c.want.warnHave)
			}
			seen := map[string]string{}
			for _, r := range RoleTable() {
				if p := out.Roles.Values[r.Name].Value; r.Kind == KindPrefix && p != None {
					if o, dup := seen[p]; dup {
						t.Errorf("%s and %s both hold %s", o, r.Name, p)
					}
					seen[p] = r.Name
				}
			}
		})
	}
}

func TestRolesReaders(t *testing.T) {
	r := Resolve(ResolveIn{Notes: []Note{
		{Key: "system/stale", Value: "zz/ yy/"},
		{Key: "system/stale_after", Value: "2d"},
	}}).Roles
	for _, c := range []struct {
		name string
		call func(Roles) any
		want any
	}{
		{"List of a list role", func(r Roles) any { return r.List("stale") }, []string{"zz/", "yy/"}},
		{"List of a none role", func(r Roles) any { return r.List("records") }, []string(nil)},
		{"Duration in days", func(r Roles) any { return r.Duration("stale_after") }, 48 * time.Hour},
		{"Duration of a name not in the table", func(r Roles) any { return r.Duration("nosuch") }, time.Duration(0)},
		{"HasPrefix under a prefix", func(r Roles) any { return r.HasPrefix("stale", "yy/a") }, true},
		{"HasPrefix not under one", func(r Roles) any { return r.HasPrefix("stale", "y/a") }, false},
		{"Prefix of a none role", func(r Roles) any { return r.Prefix("tools") }, ""},
		{"Word of a default", func(r Roles) any { return r.Word("scope_edge") }, "applies_to"},
		{"Pattern of a none role", func(r Roles) any { return r.Pattern("stem_suffix") }, (*regexp.Regexp)(nil)},
		{"Value of a name not in the table", func(r Roles) any { return r.Value("nosuch") }, ""},
		{"a zero Roles reads the default", func(r Roles) any { return Roles{}.Value("wake") }, "wake/"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.call(r); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %#v, want %#v", got, c.want)
			}
		})
	}
}

// TestDefaultsAreWhole: every role resolves with no note, its default is a value of its kind, and a zero Roles reads
// the same defaults.
func TestDefaultsAreWhole(t *testing.T) {
	d := Defaults()
	for _, r := range RoleTable() {
		if err := Check(r, r.Default); err != nil {
			t.Errorf("%s default %q: %v", r.Name, r.Default, err)
		}
		if d.Values[r.Name].Source != FromDefault {
			t.Errorf("%s source %q", r.Name, d.Values[r.Name].Source)
		}
		if (Roles{}).Value(r.Name) != r.Default {
			t.Errorf("zero Roles %s", r.Name)
		}
	}
}

func TestCheck(t *testing.T) {
	req := Role{Name: "r", Kind: KindPrefix}
	opt := Role{Name: "o", Kind: KindPrefix, Optional: true}
	for _, c := range []struct {
		name string
		r    Role
		v    string
		bad  bool
	}{
		{"prefix", req, "a/b/", false},
		{"prefix without a slash", req, "a", true},
		{"prefix with a leading slash", req, "/a/", true},
		{"prefix with an empty segment", req, "a//", true},
		{"prefix with a space", req, "a b/", true},
		{"prefix with a unicode space", req, "\vq/", true},
		{"prefix under the registry", req, "system/x/", true},
		{"none on a required prefix", req, None, true},
		{"none on an optional prefix", opt, None, false},
		{"empty", req, "", true},
		{"prefixes", Role{Kind: KindPrefixes}, "a/ b/", false},
		{"prefixes with a bad one", Role{Kind: KindPrefixes}, "a/ b", true},
		{"none on prefixes", Role{Kind: KindPrefixes}, None, false},
		{"word", Role{Kind: KindWord}, "w", false},
		{"two words as a word", Role{Kind: KindWord}, "w x", true},
		{"a form feed in a word", Role{Kind: KindWord}, "a\fb", true},
		{"none on words", Role{Kind: KindWords}, None, false},
		{"duration", Role{Kind: KindDuration}, "90m", false},
		{"duration in days", Role{Kind: KindDuration}, "3d", false},
		{"duration of zero", Role{Kind: KindDuration}, "0s", true},
		{"duration not a duration", Role{Kind: KindDuration}, "x", true},
		{"days that would wrap", Role{Kind: KindDuration}, "213504d", true},
		{"the most days", Role{Kind: KindDuration}, "36500d", false},
		{"pattern", Role{Kind: KindPattern}, "-[0-9]+$", false},
		{"pattern that does not compile", Role{Kind: KindPattern}, "(", true},
		{"none on a pattern", Role{Kind: KindPattern}, None, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := Check(c.r, c.v); (err != nil) != c.bad {
				t.Errorf("Check(%v, %q) = %v, bad %v", c.r.Kind, c.v, err, c.bad)
			}
		})
	}
}

// TestTexts: a text note's body wins over its head, a key under a text is not a text, an empty note and a text with no
// note read the table default, and vars fill.
func TestTexts(t *testing.T) {
	for _, c := range []struct {
		name      string
		notes     []Note
		text      string
		vars      map[string]string
		want      string
		wantTexts int
	}{
		{"body wins over head, vars fill", []Note{
			{Key: "system/text/zeta", Value: "head line", Body: "one {n} and {n:counter}"},
			{Key: "system/text/zeta/01", Value: "not a text"},
			{Key: "system/text/eta", Value: "short"},
		}, "zeta", map[string]string{"n": "7"}, "one 7 and 7", 2},
		{"a head alone is the text", []Note{{Key: "system/text/eta", Value: "short"}}, "eta", nil, "short", 1},
		{"an empty note reads the table default", []Note{{Key: "system/text/clear-command"}}, "clear-command", nil, "/clear", 0},
		{"no note reads the table default", nil, "clear-command", nil, "/clear", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := Resolve(ResolveIn{Notes: c.notes}).Roles
			if len(r.Texts) != c.wantTexts {
				t.Errorf("texts = %q, want %d", r.Texts, c.wantTexts)
			}
			if got := r.Text(c.text, c.vars); got != c.want {
				t.Errorf("Text(%q) = %q, want %q", c.text, got, c.want)
			}
		})
	}
}
