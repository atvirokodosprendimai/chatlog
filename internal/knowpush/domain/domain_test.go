// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
)

// made is a made-up setup: memo/ and plan/ are always knowledge, gap/ and check/ only once solved, kit/ is the tools
// shelf (inside knowledge, as a user may list it), zone/ the scope nodes.
var made = Setup{
	Knowledge: []string{"memo/", "plan/", "gap/", "check/", "kit/"},
	Solved:    []string{"gap/", "check/"},
	Tools:     "kit/",
	Scope:     "zone/",
}

const (
	skipCounter = "a counter"
	skipProject = "a project's note"
	skipTool    = "a tool note: it reaches a session when it calls the tool, never on the channel"
	skipNone    = "not under a knowledge prefix (with a solution where one is needed), nor a solution"
)

func TestClassify(t *testing.T) {
	solves := Facts{Solves: true}
	solution := Facts{Solution: true}
	for _, c := range []struct {
		name string
		in   ClassifyIn
		want ClassifyOut
	}{
		{"a global memo", ClassifyIn{made, Note{Key: "memo/a", Global: true}}, ClassifyOut{Send: true, Kind: "memo"}},
		{"a global plan", ClassifyIn{made, Note{Key: "plan/b", Global: true}}, ClassifyOut{Send: true, Kind: "plan"}},
		{"a project's memo", ClassifyIn{made, Note{Key: "memo/a"}}, ClassifyOut{Skip: skipProject}},
		{"a project's gap with a solution", ClassifyIn{made, Note{Key: "gap/x", Facts: solves}}, ClassifyOut{Skip: skipProject}},
		{"a global gap without a solution", ClassifyIn{made, Note{Key: "gap/x", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"a global gap with a solution", ClassifyIn{made, Note{Key: "gap/x", Global: true, Facts: solves}}, ClassifyOut{Send: true, Kind: "gap"}},
		{"a global check with a solution", ClassifyIn{made, Note{Key: "check/f", Global: true, Facts: solves}}, ClassifyOut{Send: true, Kind: "check"}},
		{"a global check without one", ClassifyIn{made, Note{Key: "check/f", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"a solution: a note a solved_by points at", ClassifyIn{made, Note{Key: "lib/fix", Global: true, Facts: solution}}, ClassifyOut{Send: true, Kind: KindSolution}},
		{"a note nothing solved_by points at", ClassifyIn{made, Note{Key: "lib/fix", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"a global tool note is never pushed", ClassifyIn{made, Note{Key: "kit/saw", Global: true}}, ClassifyOut{Skip: skipTool}},
		{"a project's tool note", ClassifyIn{made, Note{Key: "kit/saw"}}, ClassifyOut{Skip: skipProject}},
		{"a tool a solved_by points at is not pushed", ClassifyIn{made, Note{Key: "kit/fix", Global: true, Facts: solution}}, ClassifyOut{Skip: skipTool}},
		{"a tool note with a solution of its own is not pushed", ClassifyIn{made, Note{Key: "kit/x", Global: true, Facts: solves}}, ClassifyOut{Skip: skipTool}},
		{"a tool's name only shares letters", ClassifyIn{made, Note{Key: "kits/a", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"a shelf outside knowledge", ClassifyIn{made, Note{Key: "state/x", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"a memo's name only shares letters", ClassifyIn{made, Note{Key: "memos/a", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"a scoped memo", ClassifyIn{made, Note{Key: "memo/i", Global: true, Facts: Facts{ScopeNodes: []string{"zone/common", "zone/north"}}}},
			ClassifyOut{Send: true, Kind: "memo", Scopes: []string{"common", "north"}}},
		{"a scoped tool note", ClassifyIn{made, Note{Key: "kit/i", Global: true, Facts: Facts{ScopeNodes: []string{"zone/north"}}}}, ClassifyOut{Skip: skipTool}},
		{"a solution that is not a tool keeps kind solution", ClassifyIn{made, Note{Key: "lib/fix", Global: true, Facts: solution}}, ClassifyOut{Send: true, Kind: KindSolution}},
		{"the longest shelf names the kind", ClassifyIn{Setup{Knowledge: []string{"memo/", "memo/deep/"}}, Note{Key: "memo/deep/a", Global: true}}, ClassifyOut{Send: true, Kind: "memo/deep"}},
		{"a counter under a shelf", ClassifyIn{made, Note{Key: "plan/move-the-desk-0101/sightings", Global: true}}, ClassifyOut{Skip: skipCounter}},
		{"a counter of a solved shelf with a solution", ClassifyIn{made, Note{Key: "gap/x/sightings", Global: true, Facts: solves}}, ClassifyOut{Skip: skipCounter}},
		{"a counter of a solution", ClassifyIn{made, Note{Key: "lib/fix/sightings", Global: true, Facts: solution}}, ClassifyOut{Skip: skipCounter}},
		{"a counter of a tool note is a counter first", ClassifyIn{made, Note{Key: "kit/saw-blade-word/sightings", Global: true}}, ClassifyOut{Skip: skipCounter}},
		{"kit/sightings is a tool note, not a counter", ClassifyIn{made, Note{Key: "kit/sightings", Global: true}}, ClassifyOut{Skip: skipTool}},
		{"plan/x-sightings is a plain note", ClassifyIn{made, Note{Key: "plan/x-sightings", Global: true}}, ClassifyOut{Send: true, Kind: "plan"}},
		{"plan/sightings-count is a plain note", ClassifyIn{made, Note{Key: "plan/sightings-count", Global: true}}, ClassifyOut{Send: true, Kind: "plan"}},
		{"defaults: no shelf is knowledge", ClassifyIn{Setup{}, Note{Key: "memo/a", Global: true}}, ClassifyOut{Skip: skipNone}},
		{"defaults: a solved note on no shelf is not knowledge", ClassifyIn{Setup{}, Note{Key: "gap/x", Global: true, Facts: solves}}, ClassifyOut{Skip: skipNone}},
		{"defaults: a solution, its scope nodes not read", ClassifyIn{Setup{}, Note{Key: "kit/fix", Global: true, Facts: Facts{Solution: true, ScopeNodes: nil}}},
			ClassifyOut{Send: true, Kind: KindSolution}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCounter(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CounterIn
		want CounterOut
	}{
		{"a note's sightings", CounterIn{"memo/x/sightings"}, CounterOut{true}},
		{"a deeper note's sightings", CounterIn{"kit/saw-blade-word/sightings"}, CounterOut{true}},
		{"a one-segment shelf's note of that name", CounterIn{"kit/sightings"}, CounterOut{}},
		{"a dash is not a segment", CounterIn{"memo/x-sightings"}, CounterOut{}},
		{"a longer last segment", CounterIn{"memo/x/sightings-count"}, CounterOut{}},
		{"no slash", CounterIn{"sightings"}, CounterOut{}},
		{"empty key", CounterIn{""}, CounterOut{}},
		{"sightings in the middle", CounterIn{"memo/sightings/x"}, CounterOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Counter(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestScopeNames(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ScopeNamesIn
		want ScopeNamesOut
	}{
		{"no nodes", ScopeNamesIn{Scope: "zone/"}, ScopeNamesOut{}},
		{"two nodes", ScopeNamesIn{Scope: "zone/", Nodes: []string{"zone/common", "zone/north"}}, ScopeNamesOut{Names: []string{"common", "north"}}},
		{"a node under another prefix keeps its text", ScopeNamesIn{Scope: "zone/", Nodes: []string{"area/x"}}, ScopeNamesOut{Names: []string{"area/x"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ScopeNames(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LineIn
		want LineOut
	}{
		{"one line", LineIn{"memo/a", "head"}, LineOut{"knowledge: memo/a - head"}},
		{"first line only", LineIn{"memo/a", "head one\nsecond line"}, LineOut{"knowledge: memo/a - head one"}},
		{"spaces trimmed", LineIn{"memo/a", "  head  "}, LineOut{"knowledge: memo/a - head"}},
		{"no head", LineIn{"memo/a", ""}, LineOut{"knowledge: memo/a - "}},
		{"cut on a character", LineIn{"memo/a", strings.Repeat("ą", 400)}, LineOut{"knowledge: memo/a - " + strings.Repeat("ą", 138) + "…"}},
		{"cut at the byte bound", LineIn{"memo/a", strings.Repeat("x", 400)}, LineOut{"knowledge: memo/a - " + strings.Repeat("x", 277) + "…"}},
		{"exactly the bound is kept", LineIn{"memo/a", strings.Repeat("x", 280)}, LineOut{"knowledge: memo/a - " + strings.Repeat("x", 280)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Line(c.in)
			if got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
			if len(got.Line) > LineMax {
				t.Errorf("%d bytes over the bound", len(got.Line))
			}
		})
	}
}

func TestLinkCandidates(t *testing.T) {
	links := []Link{
		{Global: true, Solved: true, S: "gap/a", O: "kit/fix"},
		{Global: true, Solved: true, S: "check/b", O: "global/memo/c"},
		{Global: true, Solved: true, S: "memo/r", O: "kit/r"}, // the memo was knowledge when written: only the solution
		{Global: true, S: "gap/d", O: "kit/d"},                // not a solved_by
		{Solved: true, S: "gap/e", O: "kit/e"},                // not a global link
	}
	for _, c := range []struct {
		name string
		in   LinkCandidatesIn
		want LinkCandidatesOut
	}{
		{"solved shelves: the problem and the solution", LinkCandidatesIn{Solved: made.Solved, Links: links, GlobalPrefix: "global/"},
			LinkCandidatesOut{Keys: []string{"gap/a", "kit/fix", "check/b", "memo/c", "kit/r"}}},
		{"no solved shelf: the solutions only", LinkCandidatesIn{Links: links, GlobalPrefix: "global/"},
			LinkCandidatesOut{Keys: []string{"kit/fix", "memo/c", "kit/r"}}},
		{"an object in another project is no candidate", LinkCandidatesIn{Solved: made.Solved, GlobalPrefix: "global/",
			Links: []Link{{Global: true, Solved: true, S: "gap/f", O: "kit/f", OProject: "projd"}}}, LinkCandidatesOut{Keys: []string{"gap/f"}}},
		{"no links", LinkCandidatesIn{Solved: made.Solved, GlobalPrefix: "global/"}, LinkCandidatesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LinkCandidates(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%q, want %q", got.Keys, c.want.Keys)
			}
		})
	}
}

func TestCandidates(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CandidatesIn
		want CandidatesOut
	}{
		{"no keys", CandidatesIn{GlobalPrefix: "global/"}, CandidatesOut{}},
		{"one key", CandidatesIn{Keys: []string{"memo/a"}, GlobalPrefix: "global/"},
			CandidatesOut{Keys: []string{"memo/a"}, Names: []string{"memo/a", "global/memo/a"}, Global: []string{"global/memo/a"}}},
		{"sorted, each once", CandidatesIn{Keys: []string{"memo/b", "gap/a", "memo/b"}, GlobalPrefix: "global/"},
			CandidatesOut{Keys: []string{"gap/a", "memo/b"}, Names: []string{"gap/a", "memo/b", "global/gap/a", "global/memo/b"}, Global: []string{"global/gap/a", "global/memo/b"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Candidates(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCollect(t *testing.T) {
	heads := []Head{{"global/memo/a", "memo head"}, {"global/gap/x", "gap head"}, {"global/state/s", "state head"}, {"global/lib/fix", "fix head"}}
	for _, c := range []struct {
		name string
		in   CollectIn
		want CollectOut
	}{
		{"no keys", CollectIn{Setup: made, GlobalPrefix: "global/", Heads: heads}, CollectOut{}},
		{"a live note is sent", CollectIn{Setup: made, GlobalPrefix: "global/", Keys: []string{"memo/a"}, Heads: heads},
			CollectOut{[]Send{{Note{Key: "memo/a", Global: true, Head: "memo head"}, ClassifyOut{Send: true, Kind: "memo"}}}}},
		{"a key with no head is skipped", CollectIn{Setup: made, GlobalPrefix: "global/", Keys: []string{"memo/gone"}, Heads: heads}, CollectOut{}},
		{"a note outside knowledge is not sent", CollectIn{Setup: made, GlobalPrefix: "global/", Keys: []string{"state/s"}, Heads: heads}, CollectOut{}},
		{"facts are the key's own", CollectIn{Setup: made, GlobalPrefix: "global/", Keys: []string{"gap/x", "lib/fix", "memo/a"}, Heads: heads,
			Facts: map[string]Facts{"gap/x": {Solves: true}, "lib/fix": {Solution: true}, "memo/a": {ScopeNodes: []string{"zone/north"}}}},
			CollectOut{[]Send{
				{Note{Key: "gap/x", Global: true, Head: "gap head", Facts: Facts{Solves: true}}, ClassifyOut{Send: true, Kind: "gap"}},
				{Note{Key: "lib/fix", Global: true, Head: "fix head", Facts: Facts{Solution: true}}, ClassifyOut{Send: true, Kind: KindSolution}},
				{Note{Key: "memo/a", Global: true, Head: "memo head", Facts: Facts{ScopeNodes: []string{"zone/north"}}}, ClassifyOut{Send: true, Kind: "memo", Scopes: []string{"north"}}},
			}}},
		{"a gap with no facts is not sent", CollectIn{Setup: made, GlobalPrefix: "global/", Keys: []string{"gap/x"}, Heads: heads}, CollectOut{}},
		{"the last head of a key wins", CollectIn{Setup: made, GlobalPrefix: "global/", Keys: []string{"memo/a"}, Heads: []Head{{"global/memo/a", "old"}, {"global/memo/a", "new"}}},
			CollectOut{[]Send{{Note{Key: "memo/a", Global: true, Head: "new"}, ClassifyOut{Send: true, Kind: "memo"}}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Collect(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
