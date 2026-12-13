// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package knowpush

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// made is a made-up setup: memo/ and plan/ are always knowledge, gap/ and check/ only once solved, kit/ is the tools
// shelf (inside knowledge, as a user may list it), zone/ the scope nodes, linked by "within".
var made = roles(map[string]string{
	"knowledge":        "memo/ plan/ gap/ check/ kit/",
	"knowledge_solved": "gap/ check/",
	"tools":            "kit/",
	"scope":            "zone/",
	"scope_edge":       "within",
})

func roles(notes map[string]string) system.Roles {
	var in system.ResolveIn
	for k, v := range notes {
		in.Notes = append(in.Notes, system.Note{Key: system.Root + k, Value: v})
	}
	return system.Resolve(in).Roles
}

type classifyIn struct {
	Roles system.Roles
	Note  Note
}

type classifyWant struct {
	Send   bool
	Kind   string
	Scopes []string
}

// Every row is one written note under one setup: whether it is knowledge to push, of which kind, and for which scopes.
func TestClassifyTakesKnowledgeShelvesSolvedShelvesAndSolutions(t *testing.T) {
	solved := []store.Edge{{P: "solved_by", O: "kit/fix"}}
	solvedIn := []store.Edge{{S: "gap/x", P: "solved_by"}}
	for _, c := range []struct {
		name string
		in   classifyIn
		want classifyWant
	}{
		{"a global memo", classifyIn{made, Note{Key: "memo/a", Global: true}}, classifyWant{true, "memo", nil}},
		{"a global plan", classifyIn{made, Note{Key: "plan/b", Global: true}}, classifyWant{true, "plan", nil}},
		{"a project's memo", classifyIn{made, Note{Key: "memo/a"}}, classifyWant{}},
		{"a project's gap with a solution", classifyIn{made, Note{Key: "gap/x", Out: solved}}, classifyWant{}},
		{"a global gap without a solution", classifyIn{made, Note{Key: "gap/x", Global: true}}, classifyWant{}},
		{"a global gap with a solution", classifyIn{made, Note{Key: "gap/x", Global: true, Out: solved}}, classifyWant{true, "gap", nil}},
		{"fixed_by is solved_by", classifyIn{made, Note{Key: "gap/x", Global: true, Out: []store.Edge{{P: "fixed_by", O: "y"}}}}, classifyWant{true, "gap", nil}},
		{"a global check with a solution", classifyIn{made, Note{Key: "check/f", Global: true, Out: solved}}, classifyWant{true, "check", nil}},
		{"a global check without one", classifyIn{made, Note{Key: "check/f", Global: true, Out: []store.Edge{{P: "see_also", O: "y"}}}}, classifyWant{}},
		{"a solution: a note a solved_by points at", classifyIn{made, Note{Key: "lib/fix", Global: true, In: solvedIn}}, classifyWant{true, KindSolution, nil}},
		{"a note only seen from elsewhere", classifyIn{made, Note{Key: "lib/fix", Global: true, In: []store.Edge{{S: "gap/x", P: "see_also"}}}}, classifyWant{}},
		// a tool note reaches a session at the action, never on the channel
		{"a global tool note is never pushed", classifyIn{made, Note{Key: "kit/saw", Global: true}}, classifyWant{}},
		{"a project's tool note", classifyIn{made, Note{Key: "kit/saw"}}, classifyWant{}},
		{"a tool a solved_by points at is not pushed", classifyIn{made, Note{Key: "kit/fix", Global: true, In: solvedIn}}, classifyWant{}},
		{"a tool note with a solution of its own is not pushed", classifyIn{made, Note{Key: "kit/x", Global: true, Out: solved}}, classifyWant{}},
		{"a tool's name only shares letters", classifyIn{made, Note{Key: "kits/a", Global: true}}, classifyWant{}},
		{"a shelf outside knowledge", classifyIn{made, Note{Key: "state/x", Global: true}}, classifyWant{}},
		{"a memo's name only shares letters", classifyIn{made, Note{Key: "memos/a", Global: true}}, classifyWant{}},
		{"a scoped memo", classifyIn{made, Note{Key: "memo/i", Global: true, Out: []store.Edge{
			{P: "within", O: "zone/north"}, {P: "within", O: "global/zone/common"}, {P: "within", O: "zone/north"},
			{P: "see_also", O: "zone/south"}, {P: "within", O: "area/x"}}}}, classifyWant{true, "memo", []string{"common", "north"}}},
		{"a scoped tool note", classifyIn{made, Note{Key: "kit/i", Global: true, Out: []store.Edge{{P: "within", O: "zone/north"}}}}, classifyWant{}},
		{"a solution that is not a tool keeps kind solution", classifyIn{made, Note{Key: "lib/fix", Global: true, In: solvedIn, Out: []store.Edge{{P: "see_also", O: "kit/fix"}}}}, classifyWant{true, KindSolution, nil}},
		// no role notes: no shelf is knowledge, no shelf is tools, nothing is scoped; a solution is still one
		{"defaults: no shelf is knowledge", classifyIn{system.Roles{}, Note{Key: "memo/a", Global: true}}, classifyWant{}},
		{"defaults: a solved note on no shelf is not knowledge", classifyIn{system.Roles{}, Note{Key: "gap/x", Global: true, Out: solved}}, classifyWant{}},
		{"defaults: a solution, its scope edge not read", classifyIn{system.Roles{}, Note{Key: "kit/fix", Global: true, In: solvedIn,
			Out: []store.Edge{{P: "applies_to", O: "zone/north"}}}}, classifyWant{true, KindSolution, nil}},
	} {
		got := Classify(c.in.Roles, c.in.Note)
		if g := (classifyWant{got.Send, got.Kind, got.Scopes}); !reflect.DeepEqual(g, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		if !got.Send && got.Skip == "" {
			t.Errorf("%s: skipped without a reason", c.name)
		}
	}
}

// A counter note (last key segment "sightings", raised by kv_write inc) is no knowledge whatever shelf it sits under:
// its value changes on every inc, and each change would be one line in every live session.
func TestClassifySkipsACounterNote(t *testing.T) {
	solvedIn := []store.Edge{{S: "gap/x", P: "solved_by"}}
	for _, n := range []Note{
		{Key: "kit/saw-blade-word/sightings", Global: true},
		{Key: "plan/move-the-desk-0101/sightings", Global: true},
		{Key: "memo/water-the-plants-0202/sightings", Global: true},
		{Key: "gap/x/sightings", Global: true, Out: []store.Edge{{P: "solved_by", O: "kit/fix"}}},
		{Key: "lib/fix/sightings", Global: true, In: solvedIn},
		{Key: "kit/fix/sightings", Global: true, In: solvedIn},
	} {
		if got := Classify(made, n); got.Send || got.Skip != "a counter" {
			t.Errorf("%s: %+v, want not sent, skip %q", n.Key, got, "a counter")
		}
	}
	for _, n := range []Note{
		{Key: "plan/saw-blade-word", Global: true},
		{Key: "plan/sightings-count", Global: true},
		{Key: "plan/x-sightings", Global: true},
	} {
		if got := Classify(made, n); !got.Send {
			t.Errorf("%s: %+v, want sent", n.Key, got)
		}
	}
	// kit/sightings is a note about a tool of that name, not a counter: skipped as a tool note, not as a counter
	if got := Classify(made, Note{Key: "kit/sightings", Global: true}); got.Send || !strings.HasPrefix(got.Skip, "a tool note") {
		t.Errorf("kit/sightings: %+v, want skipped as a tool note", got)
	}
}

func TestFollowedIsAFollowLinePrefixOfTheScopeNode(t *testing.T) {
	for _, c := range []struct {
		roles   system.Roles
		follows []string
		scope   string
		want    bool
	}{
		{made, []string{"zone/north"}, "north", true},
		{made, []string{"global/zone/north"}, "north", true},
		{made, []string{"zone/"}, "south", true},
		{made, []string{"zone/north"}, "south", false},
		{made, []string{"state/", "memo/"}, "north", false},
		{made, []string{""}, "north", false},
		{made, nil, "common", false},
		{made, []string{"zone/common"}, "common", true},
		// a follow line is a text prefix of keys, as the wake walks it: zone/nor follows zone/north too
		{made, []string{"zone/nor"}, "north", true},
		// no scope role: no node to follow
		{system.Roles{}, []string{"zone/north", "north"}, "north", false},
	} {
		if got := Followed(c.roles, c.follows, c.scope); got != c.want {
			t.Errorf("Followed(%q, %q) = %v, want %v", c.follows, c.scope, got, c.want)
		}
	}
}

func TestLineIsOneLineCutOnACharacter(t *testing.T) {
	if got := Line("memo/a", "head one\nsecond line"); got != "knowledge: memo/a - head one" {
		t.Errorf("first line only: %q", got)
	}
	long := Line("memo/a", strings.Repeat("ą", 400))
	if len(long) > LineMax || !utf8.ValidString(long) || !strings.HasSuffix(long, "…") {
		t.Errorf("cut: %d bytes, valid %v: %q", len(long), utf8.ValidString(long), long)
	}
}

func TestLinkCandidatesAreTheSolvedProblemAndItsSolution(t *testing.T) {
	links := []NewLink{
		{Global: true, P: "solved_by", S: "gap/a", O: "kit/fix"},
		{Global: true, P: "fixed_by", S: "check/b", O: "global/memo/c"},
		{Global: true, P: "solved_by", S: "memo/r", O: "kit/r"}, // the memo was knowledge when written: only the solution
		{Global: true, P: "see_also", S: "gap/d", O: "kit/d"},
		{Global: false, P: "solved_by", S: "gap/e", O: "kit/e"},
	}
	for _, c := range []struct {
		roles system.Roles
		want  []string
	}{
		{made, []string{"gap/a", "kit/fix", "check/b", "memo/c", "kit/r"}},
		{system.Roles{}, []string{"kit/fix", "memo/c", "kit/r"}}, // no solved shelf: the solutions only
	} {
		if got := LinkCandidates(c.roles, links); !reflect.DeepEqual(got, c.want) {
			t.Errorf("candidates %q, want %q", got, c.want)
		}
	}
}

// A solved_by into another project's key (o_project) names no global note of that name: only its subject is a candidate.
func TestLinkCandidatesSkipAnObjectInAnotherProject(t *testing.T) {
	got := LinkCandidates(made, []NewLink{{Global: true, P: "solved_by", S: "gap/f", O: "kit/f", OProject: "projd"}})
	if !reflect.DeepEqual(got, []string{"gap/f"}) {
		t.Errorf("candidates %q", got)
	}
}
