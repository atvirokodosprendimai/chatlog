// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package knowpush

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Every row is one written note: whether it is knowledge to push, of which kind, and for which islands.
func TestClassifyTakesGlobalRulesLessonsSolvedGapsAndSolutions(t *testing.T) {
	solved := []store.Edge{{P: "solved_by", O: "tool/fix"}}
	for _, c := range []struct {
		name    string
		note    Note
		send    bool
		kind    string
		islands []string
	}{
		{"a global rule", Note{Key: "rule/a", Global: true}, true, KindRule, nil},
		{"a global lesson", Note{Key: "lesson/b", Global: true}, true, KindLesson, nil},
		{"a project's rule", Note{Key: "rule/a"}, false, "", nil},
		{"a project's known with a solution", Note{Key: "known/x", Out: solved}, false, "", nil},
		{"a global known without a solution", Note{Key: "known/x", Global: true}, false, "", nil},
		{"a global known with a solution", Note{Key: "known/x", Global: true, Out: solved}, true, KindKnown, nil},
		{"fixed_by is solved_by", Note{Key: "known/x", Global: true, Out: []store.Edge{{P: "fixed_by", O: "y"}}}, true, KindKnown, nil},
		{"a global fact with a solution", Note{Key: "fact/f", Global: true, Out: solved}, true, KindFact, nil},
		{"a global fact without one", Note{Key: "fact/f", Global: true, Out: []store.Edge{{P: "see_also", O: "y"}}}, false, "", nil},
		{"a solution: a note a solved_by points at", Note{Key: "lib/fix", Global: true, In: []store.Edge{{S: "known/x", P: "solved_by"}}}, true, KindSolution, nil},
		{"a note only seen from elsewhere", Note{Key: "lib/fix", Global: true, In: []store.Edge{{S: "known/x", P: "see_also"}}}, false, "", nil},
		// a tool note reaches a session at the action (the pretool rag hook), never on the channel
		{"a global tool note is never pushed", Note{Key: "tool/mrw", Global: true}, false, "", nil},
		{"a project's tool note", Note{Key: "tool/mrw"}, false, "", nil},
		{"a tool a solved_by points at is not pushed", Note{Key: "tool/fix", Global: true, In: []store.Edge{{S: "known/x", P: "solved_by"}}}, false, "", nil},
		{"a tool note with a solution of its own is not pushed", Note{Key: "tool/x", Global: true, Out: solved}, false, "", nil},
		{"a tool's name only shares letters", Note{Key: "tools/a", Global: true}, false, "", nil},
		{"now/ state is never knowledge", Note{Key: "now/x", Global: true}, false, "", nil},
		{"a rule's name only shares letters", Note{Key: "rules/a", Global: true}, false, "", nil},
		{"an island's rule", Note{Key: "rule/i", Global: true, Out: []store.Edge{
			{P: "applies_to", O: "island/island_a"}, {P: "applies_to", O: "global/island/common"}, {P: "applies_to", O: "island/island_a"},
			{P: "see_also", O: "island/island_b"}, {P: "applies_to", O: "sit/x"}}}, true, KindRule, []string{"common", "island_a"}},
		{"an island's tool note", Note{Key: "tool/i", Global: true, Out: []store.Edge{{P: "applies_to", O: "island/island_a"}}}, false, "", nil},
		{"a solution that is not a tool keeps kind solution", Note{Key: "lib/fix", Global: true, In: []store.Edge{{S: "known/x", P: "solved_by"}}, Out: []store.Edge{{P: "see_also", O: "tool/fix"}}}, true, KindSolution, nil},
	} {
		got := Classify(c.note)
		if got.Send != c.send || got.Kind != c.kind || !reflect.DeepEqual(got.Islands, c.islands) {
			t.Errorf("%s: %+v, want send %v kind %q islands %v", c.name, got, c.send, c.kind, c.islands)
		}
		if !got.Send && got.Skip == "" {
			t.Errorf("%s: skipped without a reason", c.name)
		}
	}
}

// A counter note (last key segment "sightings", raised by kv_write inc) is no knowledge whatever shelf it sits under:
// its value changes on every inc, and each change would be one line in every live session.
func TestClassifySkipsACounterNote(t *testing.T) {
	solvedIn := []store.Edge{{S: "known/x", P: "solved_by"}}
	for _, n := range []Note{
		{Key: "tool/fleet-guard-head-word/sightings", Global: true},
		{Key: "lesson/setsid-bg-cd-pid-0349/sightings", Global: true},
		{Key: "rule/ban-sleep-pkill-tail-head-1451/sightings", Global: true},
		{Key: "known/x/sightings", Global: true, Out: []store.Edge{{P: "solved_by", O: "tool/fix"}}},
		{Key: "lib/fix/sightings", Global: true, In: solvedIn},
		{Key: "tool/fix/sightings", Global: true, In: solvedIn},
	} {
		if got := Classify(n); got.Send || got.Skip != "a counter" {
			t.Errorf("%s: %+v, want not sent, skip %q", n.Key, got, "a counter")
		}
	}
	for _, n := range []Note{
		{Key: "lesson/fleet-guard-head-word", Global: true},
		{Key: "lesson/sightings-count", Global: true},
		{Key: "lesson/x-sightings", Global: true},
	} {
		if got := Classify(n); !got.Send {
			t.Errorf("%s: %+v, want sent", n.Key, got)
		}
	}
	// tool/sightings is a note about a tool of that name, not a counter: skipped as a tool note, not as a counter
	if got := Classify(Note{Key: "tool/sightings", Global: true}); got.Send || !strings.HasPrefix(got.Skip, "a tool note") {
		t.Errorf("tool/sightings: %+v, want skipped as a tool note", got)
	}
}

func TestFollowedIsAFollowLinePrefixOfTheIslandNode(t *testing.T) {
	for _, c := range []struct {
		follows []string
		island  string
		want    bool
	}{
		{[]string{"island/island_a"}, "island_a", true},
		{[]string{"global/island/island_a"}, "island_a", true},
		{[]string{"island/"}, "island_b", true},
		{[]string{"island/island_a"}, "island_b", false},
		{[]string{"now/", "rule/"}, "island_a", false},
		{[]string{""}, "island_a", false},
		{nil, "common", false},
		{[]string{"island/common"}, "common", true},
		// a follow line is a text prefix of keys, as the wake walks it: island/island_ follows island/island_a too
		{[]string{"island/island_"}, "island_a", true},
	} {
		if got := Followed(c.follows, c.island); got != c.want {
			t.Errorf("Followed(%q, %q) = %v, want %v", c.follows, c.island, got, c.want)
		}
	}
}

func TestLineIsOneLineCutOnACharacter(t *testing.T) {
	if got := Line("rule/a", "head one\nsecond line"); got != "knowledge: rule/a - head one" {
		t.Errorf("first line only: %q", got)
	}
	long := Line("rule/a", strings.Repeat("ą", 400))
	if len(long) > LineMax || !utf8.ValidString(long) || !strings.HasSuffix(long, "…") {
		t.Errorf("cut: %d bytes, valid %v: %q", len(long), utf8.ValidString(long), long)
	}
}

func TestLinkCandidatesAreTheSolvedProblemAndItsSolution(t *testing.T) {
	got := LinkCandidates([]NewLink{
		{Global: true, P: "solved_by", S: "known/a", O: "tool/fix"},
		{Global: true, P: "fixed_by", S: "fact/b", O: "global/rule/c"},
		{Global: true, P: "solved_by", S: "rule/r", O: "tool/r"}, // the rule was knowledge when written: only the solution
		{Global: true, P: "see_also", S: "known/d", O: "tool/d"},
		{Global: false, P: "solved_by", S: "known/e", O: "tool/e"},
	})
	want := []string{"known/a", "tool/fix", "fact/b", "rule/c", "tool/r"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("candidates %q, want %q", got, want)
	}
}

// A solved_by into another project's key (o_project) names no global note of that name: only its subject is a candidate.
func TestLinkCandidatesSkipAnObjectInAnotherProject(t *testing.T) {
	got := LinkCandidates([]NewLink{{Global: true, P: "solved_by", S: "known/f", O: "tool/f", OProject: "projd"}})
	if !reflect.DeepEqual(got, []string{"known/f"}) {
		t.Errorf("candidates %q", got)
	}
}
