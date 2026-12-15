// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strconv"
	"strings"
	"testing"
)

// The mode note's first word: all or scoped (any case; the rest may say why); empty is all; any other word is all and one
// line that names the note and the value.
func TestParseMode(t *testing.T) {
	for _, c := range []struct {
		value string
		mode  Mode
		warn  bool
	}{
		{"", ModeAll, false},
		{"all", ModeAll, false},
		{"scoped", ModeScoped, false},
		{" Scoped only the own node", ModeScoped, false},
		{"ALL", ModeAll, false},
		{"bogus", ModeAll, true},
		{"scope", ModeAll, true},
	} {
		t.Run(c.value, func(t *testing.T) {
			got := ParseMode(ParseModeIn{Note: "the-note", Value: c.value})
			if got.Mode != c.mode || (got.Warn != "") != c.warn {
				t.Fatalf("got %+v, want mode %q warn %v", got, c.mode, c.warn)
			}
			if c.warn {
				want := "channel: the knowledge mode the-note = " + strconv.Quote(c.value) + " is not all or scoped: all is used"
				if got.Warn != want {
					t.Errorf("warn %q, want %q", got.Warn, want)
				}
			}
		})
	}
}

// Every row is a scope prefix, the follow lines and a node name: whether the node is the session's own.
func TestOwnNode(t *testing.T) {
	for _, c := range []struct {
		name    string
		scope   string
		follows []string
		node    string
		want    bool
	}{
		{"the own node", "zone/", []string{"zone/north"}, "north", true},
		{"the global spelling", "zone/", []string{"global/zone/north"}, "north", true},
		{"a trailing slash", "zone/", []string{"zone/north/"}, "north", true},
		{"one of several follow lines", "zone/", []string{"other/", "zone/north"}, "north", true},
		{"the whole scope is not a node", "zone/", []string{"zone/"}, "north", false},
		{"a path under the node is not the node", "zone/", []string{"zone/north/sub"}, "north", false},
		{"another node", "zone/", []string{"zone/south"}, "north", false},
		{"no scope prefix", "", []string{"zone/north"}, "north", false},
		{"no scope prefix, a bare name", "", []string{"north"}, "north", false},
		{"an empty name", "zone/", []string{"zone/"}, "", false},
		{"no follow lines", "zone/", nil, "north", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := OwnNode(OwnNodeIn{ScopePrefix: c.scope, GlobalPrefix: "global/", Follows: c.follows, Name: c.node})
			if got.Own != c.want {
				t.Errorf("got %v, want %v", got.Own, c.want)
			}
		})
	}
}

// Every row is a knowledge line scoped as written, against a mode and the session's own node (zone/north): scoped takes
// only the own node's lines; the zero and a bad mode are all.
func TestTranslateModes(t *testing.T) {
	line := func(scopes string) []byte {
		s := `{"project":"global","prefix":"knowledge","seq":0,"key":"memo/x","kind":"memo","item":"knowledge: memo/x - head"`
		if scopes != "" {
			s += `,"islands":[` + scopes + `]`
		}
		return []byte(s + "}")
	}
	for _, c := range []struct {
		name   string
		scopes string
		mode   Mode
		send   bool
	}{
		{"scoped: the own node's line is sent", `"north"`, ModeScoped, true},
		{"scoped: the common node's line is skipped", `"common"`, ModeScoped, false},
		{"scoped: another node's line is skipped", `"south"`, ModeScoped, false},
		{"scoped: an unscoped line is skipped", ``, ModeScoped, false},
		{"scoped: one of several scopes is the own node", `"common","north"`, ModeScoped, true},
		{"all: an unscoped line is sent", ``, ModeAll, true},
		{"zero mode is all", ``, "", true},
		{"a bad mode word is all", ``, "bogus", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := TranslateIn{Line: line(c.scopes), Filter: Filter{Projects: []string{"0a1b2c3d"}, Knowledge: true, Mode: c.mode},
				KnowledgePrefix: "knowledge", GlobalPrefix: "global/", GlobalProject: "global",
				Followed:      func(string) bool { return true },
				OwnNode:       func(scope string) bool { return scope == "north" },
				KnowledgeLine: func(k string) string { return "told " + k }}
			out := Translate(in)
			if out.Send != c.send {
				t.Fatalf("send %v, want %v (skip %q)", out.Send, c.send, out.Skip)
			}
			if !c.send && !strings.HasPrefix(out.Skip, "knowledge mode scoped: the line is not scoped to this session's own node (scopes: ") {
				t.Errorf("skip %q", out.Skip)
			}
		})
	}
}

// In ModeScoped the own node alone decides: a line scoped to it is sent although the wake's follow check says no, and a
// nil OwnNode reads as no node being own (the line is skipped, nothing panics). In ModeAll the follow check still holds.
func TestTranslateScopedDecidesByTheOwnNodeAlone(t *testing.T) {
	line := []byte(`{"project":"global","prefix":"knowledge","seq":0,"key":"memo/x","kind":"memo","item":"knowledge: memo/x - head","islands":["north"]}`)
	north := func(scope string) bool { return scope == "north" }
	for _, c := range []struct {
		name string
		own  func(string) bool
		mode Mode
		send bool
		skip string
	}{
		{"scoped: the own node's line is sent though the follow check says no", north, ModeScoped, true, ""},
		{"scoped: a nil OwnNode: no node is own", nil, ModeScoped, false, "knowledge mode scoped:"},
		{"all: the follow check still skips a scope the wake does not follow", north, ModeAll, false, "scoped knowledge (north) this session's wake does not follow"},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := TranslateIn{Line: line, Filter: Filter{Projects: []string{"0a1b2c3d"}, Knowledge: true, Mode: c.mode},
				KnowledgePrefix: "knowledge", GlobalPrefix: "global/", GlobalProject: "global",
				Followed:      func(string) bool { return false },
				OwnNode:       c.own,
				KnowledgeLine: func(k string) string { return "told " + k }}
			out := Translate(in)
			if out.Send != c.send {
				t.Fatalf("send %v, want %v (skip %q)", out.Send, c.send, out.Skip)
			}
			if !c.send && !strings.HasPrefix(out.Skip, c.skip) {
				t.Errorf("skip %q, want it to start %q", out.Skip, c.skip)
			}
		})
	}
}
