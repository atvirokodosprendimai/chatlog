// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var keyShape = regexp.MustCompile(`^[a-z]+(/[A-Za-z0-9._-]+)+$`)

func e(s, p, o string) Link { return Link{S: s, P: p, O: o} }

// dg is a DangleIn under made-up roles (never now/ waits/ todo/, the date suffix) unless a tweak says otherwise.
func dg(live map[string]int64, edges []Link, tw ...func(*DangleIn)) DangleIn {
	in := DangleIn{Live: live, Edges: edges, Never: []string{"now/", "waits/", "todo/"}, Suffix: regexp.MustCompile(dateSuffix), GlobalPrefix: "global/", KeyShape: keyShape}
	for _, f := range tw {
		f(&in)
	}
	return in
}

func TestDangle(t *testing.T) {
	live := map[string]int64{"rule/a": 1, "rule/x-1201": 2, "rule/x-1205": 3, "rule/h": 4, "now/n": 5}
	edges := []Link{
		e("rule/a", "see_also", "rule/x-1130"),
		e("rule/a", "see_also", "global/rule/h"),
		e("rule/a", "see_also", "rule/gone"),
		e("rule/gone2", "affects", "rule/a"),
		e("rule/a", "see_also", "chat:9"),
		e("rule/a", "see_also", "docs/x.md"), // a path, not a key: no live key starts with docs/
		e("rule/a", "see_also", "now/n-1"),
		e("rule/a", "see_also", "rule/x-1130"),
		e("rule/x-1205", "see_also", "rule/x-1100"),
		e("rule/a", "see_also", "global/now/n"),
		e("rule/x-1130", "see_also", "rule/a"),
	}
	memoLive := map[string]int64{"memo/a": 1, "memo/x-v2": 2, "zone/n": 3}
	memoEdges := []Link{e("memo/a", "see_also", "memo/x-v1"), e("memo/a", "see_also", "global/zone/n")}
	vSuffix := func(in *DangleIn) { in.Suffix = regexp.MustCompile(`-v[0-9]+$`) }
	for _, c := range []struct {
		name string
		in   DangleIn
		want DangleOut
	}{
		{"repoint or delete", dg(live, edges), DangleOut{[]DanglingFix{
			{e("rule/a", "see_also", "rule/x-1130"), FixRepoint, e("rule/a", "see_also", "rule/x-1205"), WhyFamily},
			{e("rule/a", "see_also", "global/rule/h"), FixRepoint, e("rule/a", "see_also", "rule/h"), WhyGlobal},
			{e("rule/a", "see_also", "rule/gone"), FixDelete, Link{}, WhyGone},
			{e("rule/gone2", "affects", "rule/a"), FixDelete, Link{}, WhyGone},
			{e("rule/a", "see_also", "now/n-1"), FixDelete, Link{}, WhyGone},
			{e("rule/x-1205", "see_also", "rule/x-1100"), FixDelete, Link{}, WhyGone}, // the newest of its family is itself
			{e("rule/a", "see_also", "global/now/n"), FixDelete, Link{}, WhyGone},     // never repointed into now/
			{e("rule/x-1130", "see_also", "rule/a"), FixRepoint, e("rule/x-1205", "see_also", "rule/a"), WhyFamily},
		}}},
		{"no never and no suffix: a global key goes to its live key, a gone family member goes", dg(memoLive, memoEdges, func(in *DangleIn) { in.Never, in.Suffix = nil, nil }),
			DangleOut{[]DanglingFix{{memoEdges[0], FixDelete, Link{}, WhyGone}, {memoEdges[1], FixRepoint, e("memo/a", "see_also", "zone/n"), WhyGlobal}}}},
		{"a stem suffix finds the family, a never folder is no repoint target", dg(memoLive, memoEdges, vSuffix, func(in *DangleIn) { in.Never = []string{"zone/"} }),
			DangleOut{[]DanglingFix{{memoEdges[0], FixRepoint, e("memo/a", "see_also", "memo/x-v2"), WhyFamily}, {memoEdges[1], FixDelete, Link{}, WhyGone}}}},
		{"edges between live keys dangle nowhere", dg(live, []Link{e("rule/a", "see_also", "rule/h"), e("rule/a", "see_also", "chat:1")}), DangleOut{}},
		{"the same edge twice is judged once", dg(live, []Link{e("rule/a", "see_also", "rule/gone"), e("rule/a", "see_also", "rule/gone")}),
			DangleOut{[]DanglingFix{{e("rule/a", "see_also", "rule/gone"), FixDelete, Link{}, WhyGone}}}},
		{"no key shape: an object is never taken for a key", dg(live, []Link{e("rule/a", "see_also", "rule/gone")}, func(in *DangleIn) { in.KeyShape = nil }), DangleOut{}},
		{"a repoint to the other end itself is a delete", dg(map[string]int64{"rule/a": 1}, []Link{e("rule/a", "see_also", "global/rule/a")}),
			DangleOut{[]DanglingFix{{e("rule/a", "see_also", "global/rule/a"), FixDelete, Link{}, WhyGone}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Dangle(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got\n%v\nwant\n%v", got, c.want)
			}
		})
	}
}

func TestChunkEdges(t *testing.T) {
	for _, c := range []struct {
		name string
		in   EdgesIn
		want ChunkEdgesOut
	}{
		{"out-edges then in-edges of each key", EdgesIn{Keys: []string{"rule/a", "rule/b"},
			Out: map[string][]Edge{"rule/a": {{P: "see_also", O: "rule/x"}}, "rule/b": {{P: "p", O: "chat:1"}}},
			In:  map[string][]Edge{"rule/a": {{S: "rule/c", P: "affects"}}}},
			ChunkEdgesOut{[]Link{e("rule/a", "see_also", "rule/x"), e("rule/c", "affects", "rule/a"), e("rule/b", "p", "chat:1")}}},
		{"an edge into another project's key is left out", EdgesIn{Keys: []string{"rule/a"}, Out: map[string][]Edge{"rule/a": {{P: "see_also", O: "rule/b", OProject: "q"}}}}, ChunkEdgesOut{}},
		{"no keys", EdgesIn{}, ChunkEdgesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ChunkEdges(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PlanIn
		want PlanOut
	}{
		{"a head line and a line per fix", PlanIn{[]DanglingFix{
			{e("rule/a", "see_also", "rule/x-1130"), FixRepoint, e("rule/a", "see_also", "rule/x-1205"), WhyFamily},
			{e("rule/a", "see_also", "rule/gone"), FixDelete, Link{}, WhyGone},
			{e("rule/gone2", "affects", "rule/a"), FixDelete, Link{}, WhyGone}}},
			PlanOut{"dangling 3: repoint 1, delete 2\n" +
				"repoint\trule/a\tsee_also\trule/x-1130\trule/a\trule/x-1205\tfamily\n" +
				"delete\trule/a\tsee_also\trule/gone\t\t\tgone\n" +
				"delete\trule/gone2\taffects\trule/a\t\t\tgone\n", 1, 2}},
		{"no fixes", PlanIn{}, PlanOut{"dangling 0: repoint 0, delete 0\n", 0, 0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Plan(c.in); got != c.want {
				t.Fatalf("got %q\nwant %q", got.Text, c.want.Text)
			}
		})
	}
}

func TestParsePlan(t *testing.T) {
	type want struct {
		add, del  []Link
		errPrefix string
	}
	for _, c := range []struct {
		name string
		in   string
		want want
	}{
		{"the head line is skipped, a repoint deletes and adds, a delete deletes",
			"dangling 3: repoint 1, delete 2\nrepoint\trule/a\tsee_also\trule/x-1130\trule/a\trule/x-1205\tfamily\n\ndelete\trule/a\tsee_also\trule/gone\t\t\tgone\n",
			want{[]Link{e("rule/a", "see_also", "rule/x-1205")}, []Link{e("rule/a", "see_also", "rule/x-1130"), e("rule/a", "see_also", "rule/gone")}, ""}},
		{"blank lines only", "\n\n", want{}},
		{"a short line refuses the plan", "repoint\trule/a\tsee_also\n", want{nil, nil, "plan line 1 is not a fix"}},
		{"a repoint with no new end refuses the plan", "delete\ta\tp\to\t\t\tgone\nrepoint\ta\tp\to\t\t\tfamily\n", want{nil, nil, "plan line 2 is not a fix"}},
		{"an empty s refuses the plan", "delete\t\tp\to\t\t\tgone\n", want{nil, nil, "plan line 1 is not a fix"}},
		{"an unknown fix refuses the plan", "keep\ta\tp\to\t\t\tgone\n", want{nil, nil, "plan line 1 is not a fix"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParsePlan(ParsePlanIn{Plan: strings.NewReader(c.in), LineMax: 1 << 16})
			if c.want.errPrefix == "" && err != nil || c.want.errPrefix != "" && (err == nil || !strings.HasPrefix(err.Error(), c.want.errPrefix)) {
				t.Fatalf("error %v, want prefix %q", err, c.want.errPrefix)
			}
			if !slices.Equal(got.Add, c.want.add) || !slices.Equal(got.Del, c.want.del) {
				t.Fatalf("got add %v del %v\nwant add %v del %v", got.Add, got.Del, c.want.add, c.want.del)
			}
		})
	}
}
