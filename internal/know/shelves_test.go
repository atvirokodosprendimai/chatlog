// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// roles resolves made-up role notes: pairs of a role name (or text/<name>) and its value. A text's value is its body.
func roles(t *testing.T, pairs ...string) system.Roles {
	t.Helper()
	var notes []system.Note
	for i := 0; i < len(pairs); i += 2 {
		n := system.Note{Key: system.Root + pairs[i], Value: pairs[i+1]}
		if strings.HasPrefix(pairs[i], "text/") {
			n.Value, n.Body = "made-up head", pairs[i+1]
		}
		notes = append(notes, n)
	}
	out := system.Resolve(system.ResolveIn{Notes: notes})
	if len(out.Warnings) != 0 {
		t.Fatalf("made-up roles warn: %v", out.Warnings)
	}
	return out.Roles
}

// made is one invented setup: every role this package reads moved off its default, every text it shows rewritten.
func made(t *testing.T) system.Roles {
	return roles(t, "situations", "case/", "hooks", "hk/", "knowledge", "fact-x/ note-v/", "tools", "tool-z/",
		"library", "shelf-y/", "library_legend", "legend-z/", "recall_skip", "skip-w/",
		"text/context-checkpoint", "MADE UP {meter}", "text/situation-call", "calls: {situations}",
		"text/check-unwritten", "unwritten {tools}", "text/check-unrecalled", "unrecalled")
}

func TestShelvesKeysFollowTheRoles(t *testing.T) {
	type out struct{ Prompt, Sit, Check, Armed, Done, Recall string }
	for _, c := range []struct {
		name string
		in   Shelves
		want out
	}{
		{"the zero roles read the defaults", Shelves{},
			out{"hook/prompt/", "situation/", "hook/check/", "situation/g/armed", "situation/g/done", "situation/g/recall"}},
		{"made-up roles", Shelves{made(t)},
			out{"hk/prompt/", "case/", "hk/check/", "case/g/armed", "case/g/done", "case/g/recall"}},
	} {
		s := c.in
		got := out{s.Prompt(), s.Sit(), s.Check(), s.ArmedKey("g", ""), s.DoneKey("g", ""), s.RecallKey("g")}
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestSituationNotesAreReadUnderTheSituationsRole(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	rows := append(kvs(
		"case/a/sig/1", "Bash :: x",
		"case/a/words/1", "hello",
		"case/a/on/1", "startup",
		"case/b/sig/1", "no separator",
		"situation/c/sig/1", "Bash :: y",
		"situation/c/words/1", "bye",
		"situation/c/on/1", "clear",
		"situation/d/words/1", "(",
		"cxse/e/sig/1", "Bash :: z", // a dot in a prefix is a dot, not any character
		"c.se/f/sig/1", "Bash :: z",
	), store.KV{Key: "case/a/armed", Value: "startup x", Time: t0}, store.KV{Key: "situation/c/armed", Value: "clear x", Time: t0})
	type out struct{ Sigs, Words, Ons, Bad, Owed []string }
	for _, c := range []struct {
		name string
		in   Shelves
		want out
	}{
		{"the zero roles read situation/", Shelves{}, out{[]string{"c"}, []string{"c"}, []string{"c"}, []string{"situation/d/words/1"}, []string{"c"}}},
		{"made-up situations", Shelves{made(t)}, out{[]string{"a"}, []string{"a"}, []string{"a"}, []string{"case/b/sig/1"}, []string{"a"}}},
		{"a prefix with a dot", Shelves{roles(t, "situations", "c.se/")}, out{Sigs: []string{"f"}}},
	} {
		s := c.in
		sigs, bad1 := s.ParseSigs(rows)
		words, bad2 := s.ParseWords(rows)
		ons, bad3 := s.ParseOns(rows)
		var got out
		for _, x := range sigs {
			got.Sigs = append(got.Sigs, x.Group)
		}
		for _, x := range words {
			got.Words = append(got.Words, x.Group)
		}
		for _, x := range ons {
			got.Ons = append(got.Ons, x.Group)
		}
		got.Bad = append(append(append(got.Bad, bad1...), bad2...), bad3...)
		for _, a := range s.Owed(rows, "") {
			got.Owed = append(got.Owed, a.Group)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestPromptPiecesFollowTheRoles(t *testing.T) {
	rows := kvs(
		"hk/prompt/1", "made one",
		"hook/prompt/1", "default one",
		"hk/check/skip/1", "tick-a",
		"hook/check/skip/1", "tick-b",
		"hk/check/rule/1", "only two :: parts",
		"hook/check/rule/1", "x :: y",
	)
	hits := []search.KVHit{hit("skip-w/a", 0.9, false), hit("hk/prompt/1", 0.9, false), hit("hook/prompt/1", 0.9, false), hit("other/b", 0.9, false)}
	type out struct {
		Notes     string
		Skip, Bad []string
		Recall    []string
		Situation string
		Call      string
	}
	for _, c := range []struct {
		name string
		in   Shelves
		want out
	}{
		{"the zero roles", Shelves{}, out{"hook/prompt/1: default one", []string{"tick-b"}, []string{"hook/check/rule/1"},
			[]string{"skip-w/a", "hk/prompt/1", "other/b"}, "situation/g w | rules: r",
			"situation recognised (its move, then its rules by key): a || b"}},
		{"made-up roles", Shelves{made(t)}, out{"hk/prompt/1: made one", []string{"tick-a"}, []string{"hk/check/rule/1"},
			[]string{"hook/prompt/1", "other/b"}, "case/g w | rules: r", "calls: a || b"}},
	} {
		s := c.in
		r, bad := s.ParseRules(rows)
		got := out{Notes: s.Notes(rows), Skip: r.Skip, Bad: bad, Situation: s.Situation("g", "w", []string{"r"}), Call: s.SituationCall([]string{"a", "b"})}
		for _, h := range s.PickRecall(hits) {
			got.Recall = append(got.Recall, h.Key)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestLinkedNotesPrintedWholeAreTheKnowledgeShelves(t *testing.T) {
	rows := kvs("fact-x/a", "1", "global/note-v/b", "2", "tool-z/c", "3", "rule/d", "4", "case/e", "5")
	for _, c := range []struct {
		name string
		in   Shelves
		want []string
	}{
		{"the zero roles print none whole", Shelves{}, nil},
		{"knowledge and tools, global/ forms too", Shelves{made(t)}, []string{"fact-x/a", "global/note-v/b", "tool-z/c"}},
		{"no tools shelf", Shelves{roles(t, "knowledge", "fact-x/")}, []string{"fact-x/a"}},
	} {
		var got []string
		for _, m := range c.in.LinkedValues(LinkedIn{Rows: rows, Cap: 8192}).Printed {
			got = append(got, m[:strings.LastIndex(m, "@")])
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLibrariesFollowTheLibraryRoles(t *testing.T) {
	for _, c := range []struct {
		name   string
		in     Shelves
		linked []string
		want   []Lib
	}{
		{"the zero roles: no library", Shelves{}, []string{"legend-z/x", "shelf-y/w", "lib/q"}, nil},
		{"a legend names the library once", Shelves{made(t)}, []string{"legend-z/x", "legend-z/y/z", "legend-z/", "shelf-y/w", "rule/a", "legend-z/x"},
			[]Lib{{Name: "x", Under: "shelf-y/x/"}}},
		{"a legend over two libraries", Shelves{roles(t, "library", "shelf-y/ shelf-v/", "library_legend", "legend-z/")}, []string{"legend-z/x"},
			[]Lib{{Name: "x", Under: "shelf-y/x/"}, {Name: "x", Under: "shelf-v/x/"}}},
		{"no legend: a library key names it", Shelves{roles(t, "library", "shelf-y/ shelf-v/")}, []string{"shelf-y/w", "shelf-v/u", "shelf-y/w/q", "legend-z/x", "shelf-y/w"},
			[]Lib{{Name: "w", Under: "shelf-y/w/"}, {Name: "u", Under: "shelf-v/u/"}}},
	} {
		if got := c.in.Libs(c.linked); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	got := Shelves{}.LibText(Lib{Name: "x", Under: "shelf-y/x/"}, kvs("shelf-y/x/1", "one", "shelf-y/x/2", "two"))
	if want := "shelf-y/x (loaded once this session): shelf-y/x/1: one ;; shelf-y/x/2: two"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestBuiltInMissesAreTheTextsTheRolesGive(t *testing.T) {
	turn := Turn{Prompt: "why?", Uses: []Use{use("Edit", `{}`), use("Write", `{}`), use("Edit", `{}`)}}
	for _, c := range []struct {
		name string
		in   Shelves
		want []string
	}{
		{"the defaults report neither", Shelves{}, nil},
		{"made-up texts", Shelves{made(t)}, []string{"unwritten Edit x2, Write x1", "unrecalled"}},
		{"one text set", Shelves{roles(t, "text/check-unrecalled", "unrecalled only")}, []string{"unrecalled only"}},
	} {
		if got := c.in.Audit(turn, Rules{}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
