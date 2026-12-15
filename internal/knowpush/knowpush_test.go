// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package knowpush

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The logic of the knowledge push is tested in internal/knowpush/domain; this is the shell: the roles and the store's
// edges and notes mapped into the domain's In, and the events made of what it says.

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

// Every row is one written note, its edges and the roles: whether it is knowledge to push, of which kind, for which scopes.
func TestClassifyMapsTheRolesAndTheEdges(t *testing.T) {
	solved := []store.Edge{{P: "solved_by", O: "kit/fix"}}
	solvedIn := []store.Edge{{S: "gap/x", P: "solved_by"}}
	for _, c := range []struct {
		name  string
		roles system.Roles
		note  Note
		want  ClassifyOut
	}{
		{"a global memo", made, Note{Key: "memo/a", Global: true}, ClassifyOut{Send: true, Kind: "memo"}},
		{"a global gap with a solution", made, Note{Key: "gap/x", Global: true, Out: solved}, ClassifyOut{Send: true, Kind: "gap"}},
		{"fixed_by is solved_by", made, Note{Key: "gap/x", Global: true, Out: []store.Edge{{P: "fixed_by", O: "y"}}}, ClassifyOut{Send: true, Kind: "gap"}},
		{"a global gap with another edge only", made, Note{Key: "gap/x", Global: true, Out: []store.Edge{{P: "see_also", O: "y"}}},
			ClassifyOut{Skip: "not under a knowledge prefix (with a solution where one is needed), nor a solution"}},
		{"a solution: a note a solved_by points at", made, Note{Key: "lib/fix", Global: true, In: solvedIn}, ClassifyOut{Send: true, Kind: KindSolution}},
		{"a note only seen from elsewhere", made, Note{Key: "lib/fix", Global: true, In: []store.Edge{{S: "gap/x", P: "see_also"}}},
			ClassifyOut{Skip: "not under a knowledge prefix (with a solution where one is needed), nor a solution"}},
		{"a tool note is never pushed", made, Note{Key: "kit/saw", Global: true}, ClassifyOut{Skip: "a tool note: it reaches a session when it calls the tool, never on the channel"}},
		{"a scoped memo", made, Note{Key: "memo/i", Global: true, Out: []store.Edge{
			{P: "within", O: "zone/north"}, {P: "within", O: "global/zone/common"}, {P: "within", O: "zone/north"},
			{P: "see_also", O: "zone/south"}, {P: "within", O: "area/x"}}}, ClassifyOut{Send: true, Kind: "memo", Scopes: []string{"common", "north"}}},
		{"defaults: no shelf is knowledge", system.Roles{}, Note{Key: "memo/a", Global: true},
			ClassifyOut{Skip: "not under a knowledge prefix (with a solution where one is needed), nor a solution"}},
		{"defaults: a solution, its scope edge not read", system.Roles{}, Note{Key: "kit/fix", Global: true, In: solvedIn,
			Out: []store.Edge{{P: "applies_to", O: "zone/north"}}}, ClassifyOut{Send: true, Kind: KindSolution}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.roles, c.note); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestScopesAreTheWakesNodesWithoutThePrefix(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles system.Roles
		out   []store.Edge
		want  []string
	}{
		{"made up", made, []store.Edge{{P: "within", O: "zone/north"}, {P: "within", O: "global/zone/common"}}, []string{"common", "north"}},
		{"no scope edge", made, []store.Edge{{P: "see_also", O: "zone/north"}}, nil},
		{"no scope role", system.Roles{}, []store.Edge{{P: "within", O: "zone/north"}}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Scopes(c.roles, c.out); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestCounterAndLineKeepTheirAPI(t *testing.T) {
	for _, c := range []struct {
		name string
		got  any
		want any
	}{
		{"a counter", Counter("plan/x/sightings"), true},
		{"not a counter", Counter("kit/sightings"), false},
		{"a line", Line("memo/a", "head one\nsecond"), "knowledge: memo/a - head one"},
		{"the prefix", Prefix, "knowledge"},
		{"the solution kind", KindSolution, "solution"},
		{"the counter segment", CounterSegment, "sightings"},
		{"the line bound", LineMax, 300},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !reflect.DeepEqual(c.got, c.want) {
				t.Errorf("%v, want %v", c.got, c.want)
			}
		})
	}
}

func TestFollowedIsAFollowLinePrefixOfTheScopeNode(t *testing.T) {
	for _, c := range []struct {
		name    string
		roles   system.Roles
		follows []string
		scope   string
		want    bool
	}{
		{"the node", made, []string{"zone/north"}, "north", true},
		{"a global spelling", made, []string{"global/zone/north"}, "north", true},
		{"all scopes", made, []string{"zone/"}, "south", true},
		{"another node", made, []string{"zone/north"}, "south", false},
		{"other shelves", made, []string{"state/", "memo/"}, "north", false},
		{"an empty follow line follows nothing", made, []string{""}, "north", false},
		{"no follow line", made, nil, "common", false},
		{"the common scope", made, []string{"zone/common"}, "common", true},
		// a follow line is a text prefix of keys, as the wake walks it: zone/nor follows zone/north too
		{"a text prefix", made, []string{"zone/nor"}, "north", true},
		// no scope role: no node to follow
		{"no scope role", system.Roles{}, []string{"zone/north", "north"}, "north", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Followed(c.roles, c.follows, c.scope); got != c.want {
				t.Errorf("Followed(%q, %q) = %v, want %v", c.follows, c.scope, got, c.want)
			}
		})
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
		name  string
		roles system.Roles
		links []NewLink
		want  []string
	}{
		{"made up", made, links, []string{"gap/a", "kit/fix", "check/b", "memo/c", "kit/r"}},
		{"no solved shelf: the solutions only", system.Roles{}, links, []string{"kit/fix", "memo/c", "kit/r"}},
		// A solved_by into another project's key (o_project) names no global note of that name: only its subject is a candidate.
		{"an object in another project", made, []NewLink{{Global: true, P: "solved_by", S: "gap/f", O: "kit/f", OProject: "projd"}}, []string{"gap/f"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LinkCandidates(c.roles, c.links); !reflect.DeepEqual(got, c.want) {
				t.Errorf("candidates %q, want %q", got, c.want)
			}
		})
	}
}

// fakeStore answers Collect's two reads from what a test holds.
type fakeStore struct {
	out, in map[string][]store.Edge
	kvs     []store.KV
}

func (f fakeStore) KVEdges(context.Context, string, []string, time.Time) (map[string][]store.Edge, map[string][]store.Edge, error) {
	return f.out, f.in, nil
}

func (f fakeStore) KVRead(context.Context, string, []string, []string, time.Time) ([]store.KV, error) {
	return f.kvs, nil
}

func TestCollectMakesTheEventsOfTheLiveKnowledgeNotes(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	st := fakeStore{
		out: map[string][]store.Edge{
			"gap/x":  {{P: "fixed_by", O: "kit/fix"}},
			"memo/a": {{P: "within", O: "zone/north"}},
		},
		in: map[string][]store.Edge{store.GlobalPrefix + "lib/fix": {{S: "gap/x", P: "solved_by"}}},
		kvs: []store.KV{
			{Project: store.GlobalProject, Key: store.GlobalPrefix + "memo/a", Value: "memo head\nmore"},
			{Project: store.GlobalProject, Key: store.GlobalPrefix + "gap/x", Value: "gap head"},
			{Project: store.GlobalProject, Key: store.GlobalPrefix + "lib/fix", Value: "fix head"},
			{Project: "other", Key: "memo/zzz", Value: "a project's note"},
		},
	}
	for _, c := range []struct {
		name string
		in   CollectIn
		want []kvq.Event
	}{
		{"no keys", CollectIn{Store: st, At: at, Roles: made}, nil},
		{"live notes in key order, repeats once, gone and project notes skipped",
			CollectIn{Store: st, At: at, Roles: made, Keys: []string{"memo/a", "gap/x", "memo/a", "memo/gone", "memo/zzz", "lib/fix"}},
			[]kvq.Event{
				{Project: store.GlobalProject, Prefix: "knowledge", Key: "gap/x", Item: "knowledge: gap/x - gap head", Kind: "gap", At: at},
				{Project: store.GlobalProject, Prefix: "knowledge", Key: "lib/fix", Item: "knowledge: lib/fix - fix head", Kind: "solution", At: at},
				{Project: store.GlobalProject, Prefix: "knowledge", Key: "memo/a", Item: "knowledge: memo/a - memo head", Kind: "memo", Scopes: []string{"north"}, At: at},
			}},
		{"defaults: no shelf is knowledge, a solution still is", CollectIn{Store: st, At: at, Keys: []string{"memo/a", "lib/fix"}},
			[]kvq.Event{{Project: store.GlobalProject, Prefix: "knowledge", Key: "lib/fix", Item: "knowledge: lib/fix - fix head", Kind: "solution", At: at}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Collect(context.Background(), c.in)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
