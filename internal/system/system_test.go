// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package system

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// TestResolveRoles: a note of the right kind is the role's value; no note, or a bad one, is the default, named as such.
func TestResolveRoles(t *testing.T) {
	out := Resolve(ResolveIn{Notes: []Note{
		{Key: "system/hooks", Value: "hk/"},
		{Key: "system/stale", Value: "zz/ yy/"},
		{Key: "system/stale_after", Value: "2d"},
		{Key: "system/cursor", Value: "no-slash"},
		{Key: "system/nosuch", Value: "x/"},
		{Key: "other/key", Value: "ignored"},
	}})
	r := out.Roles
	for _, c := range []struct{ role, want, source string }{
		{"hooks", "hk/", FromNote},
		{"stale", "zz/ yy/", FromNote},
		{"wake", "wake/", FromDefault},
		{"cursor", "cursor/", "default (invalid note: prefix \"no-slash\" does not end in /)"},
	} {
		if got := r.Values[c.role]; got.Value != c.want || got.Source != c.source {
			t.Errorf("%s = %+v, want %q from %q", c.role, got, c.want, c.source)
		}
	}
	if got := r.List("stale"); !slices.Equal(got, []string{"zz/", "yy/"}) {
		t.Errorf("List(stale) = %q", got)
	}
	if got := r.Duration("stale_after"); got != 48*time.Hour {
		t.Errorf("Duration = %v", got)
	}
	if !r.HasPrefix("stale", "yy/a") || r.HasPrefix("stale", "y/a") {
		t.Error("HasPrefix wrong")
	}
	if r.List("records") != nil || r.Prefix("tools") != "" || r.Pattern("stem_suffix") != nil {
		t.Error("a none role must read empty")
	}
	if len(out.Warnings) != 2 || !strings.Contains(strings.Join(out.Warnings, "\n"), "system/nosuch: no such role") {
		t.Errorf("warnings = %q", out.Warnings)
	}
}

// TestResolveNeverTwo: two single-prefix roles on one prefix: the earlier in the table keeps it, the later reads its
// default; a later role whose default is that prefix too reads none (optional) and warns.
func TestResolveNeverTwo(t *testing.T) {
	out := Resolve(ResolveIn{Notes: []Note{
		{Key: "system/hooks", Value: "same/"},
		{Key: "system/wake", Value: "same/"},
		{Key: "system/tools", Value: "hook/"},
		{Key: "system/scope", Value: "same/"},
	}})
	v := out.Roles.Values
	if v["hooks"].Value != "same/" || v["wake"].Value != "wake/" || v["scope"].Value != None {
		t.Errorf("hooks %v wake %v scope %v", v["hooks"], v["wake"], v["scope"])
	}
	if v["tools"].Value != "hook/" {
		t.Errorf("tools = %v: hooks moved off hook/, so tools may hold it", v["tools"])
	}
	seen := map[string]string{}
	for _, r := range RoleTable() {
		if p := v[r.Name].Value; r.Kind == KindPrefix && p != None {
			if o, dup := seen[p]; dup {
				t.Errorf("%s and %s both hold %s", o, r.Name, p)
			}
			seen[p] = r.Name
		}
	}
	if len(out.Warnings) != 2 {
		t.Errorf("warnings = %q", out.Warnings)
	}
}

// TestDefaultsAreWhole: every role resolves with no note, its default is a value of its kind, and no two
// single-prefix defaults collide; a zero Roles reads the same defaults.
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
	if len(Resolve(ResolveIn{}).Warnings) != 0 {
		t.Error("defaults warn")
	}
}

// TestCheckKinds: each kind's values, and "-" only where the role takes none.
func TestCheckKinds(t *testing.T) {
	req := Role{Name: "r", Kind: KindPrefix}
	opt := Role{Name: "o", Kind: KindPrefix, Optional: true}
	for _, c := range []struct {
		r   Role
		v   string
		bad bool
	}{
		{req, "a/b/", false}, {req, "a", true}, {req, "/a/", true}, {req, "a//", true}, {req, "a b/", true},
		{req, "system/x/", true}, {req, None, true}, {opt, None, false}, {req, "", true},
		{Role{Kind: KindPrefixes}, "a/ b/", false}, {Role{Kind: KindPrefixes}, "a/ b", true}, {Role{Kind: KindPrefixes}, None, false},
		{Role{Kind: KindWord}, "w", false}, {Role{Kind: KindWord}, "w x", true},
		{Role{Kind: KindDuration}, "90m", false}, {Role{Kind: KindDuration}, "3d", false}, {Role{Kind: KindDuration}, "0s", true}, {Role{Kind: KindDuration}, "x", true},
		{Role{Kind: KindPattern}, "-[0-9]+$", false}, {Role{Kind: KindPattern}, "(", true},
	} {
		if err := Check(c.r, c.v); (err != nil) != c.bad {
			t.Errorf("Check(%v, %q) = %v, bad %v", c.r.Kind, c.v, err, c.bad)
		}
	}
}

// TestTextsAndFill: a text note's body wins over its head, a key under a text is not a text, a text with no note is
// the table default, and vars fill.
func TestTextsAndFill(t *testing.T) {
	r := Resolve(ResolveIn{Notes: []Note{
		{Key: "system/text/zeta", Value: "head line", Body: "one {n} and {n:counter}"},
		{Key: "system/text/zeta/01", Value: "not a text"},
		{Key: "system/text/eta", Value: "short"},
	}}).Roles
	if len(r.Texts) != 2 || r.Texts["zeta"] != "one {n} and {n:counter}" {
		t.Errorf("texts = %q", r.Texts)
	}
	if got := r.Text("zeta", map[string]string{"n": "7"}); got != "one 7 and 7" {
		t.Errorf("filled = %q", got)
	}
	if got := r.Text("eta", nil); got != "short" {
		t.Errorf("eta = %q", got)
	}
}
