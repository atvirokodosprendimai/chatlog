// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"fmt"
	"reflect"
	"testing"
)

// linkLoops is pure: the links of one call and the live supersedes edges in, the loops out. Keys are as the store
// qualifies them (a global key carries global/), so the table needs no store.
func TestLinkLoops(t *testing.T) {
	l := func(s, p, o string) Link { return Link{S: s, P: p, O: o} }
	sup := KVSupersedes
	loopAt := func(i int, k Link, path ...string) LoopsOut {
		return LoopsOut{Refused: []Loop{{Link: k, Index: i, Path: path}}}
	}
	loop := func(k Link, path ...string) LoopsOut { return loopAt(0, k, path...) }
	// chain(n): live rule/n1 > rule/n2 > ... > rule/n<n> > rule/n0, so the add rule/n0 > rule/n1 closes a cycle whose way
	// back from the object is n edges; path is that cycle as a refusal names it.
	chain := func(n int) (live []Link, path []string) {
		path = []string{"rule/n0"}
		for i := 1; i <= n; i++ {
			next := fmt.Sprintf("rule/n%d", (i+1)%(n+1))
			live, path = append(live, l(fmt.Sprintf("rule/n%d", i), sup, next)), append(path, fmt.Sprintf("rule/n%d", i))
		}
		return live, append(path, "rule/n0")
	}
	close0 := l("rule/n0", sup, "rule/n1")
	atBound, atBoundPath := chain(LoopDepth)
	pastBound, _ := chain(LoopDepth + 1)
	for _, c := range []struct {
		name string
		in   LoopsIn
		want LoopsOut
	}{
		{"self edge", LoopsIn{Add: []Link{l("rule/a", sup, "rule/a")}},
			loop(l("rule/a", sup, "rule/a"), "rule/a", "rule/a")},
		{"global self edge", LoopsIn{Add: []Link{l("global/rule/g", sup, "global/rule/g")}},
			loop(l("global/rule/g", sup, "global/rule/g"), "global/rule/g", "global/rule/g")},
		{"self edge of any predicate", LoopsIn{Add: []Link{l("rule/a", "see_also", "rule/a")}},
			loop(l("rule/a", "see_also", "rule/a"), "rule/a", "rule/a")},
		{"the same name in another project passes", LoopsIn{Add: []Link{{S: "rule/a", P: sup, O: "rule/a", OProject: "B"}}},
			LoopsOut{}},
		{"a global key and a project key of one name pass", LoopsIn{Add: []Link{l("rule/a", sup, "global/rule/a")}},
			LoopsOut{}},
		{"2-cycle with a live edge", LoopsIn{Add: []Link{l("rule/a", sup, "rule/b")}, Live: []Link{l("rule/b", sup, "rule/a")}},
			loop(l("rule/a", sup, "rule/b"), "rule/a", "rule/b", "rule/a")},
		{"3-cycle", LoopsIn{Add: []Link{l("rule/z", sup, "rule/x")}, Live: []Link{l("rule/x", sup, "rule/y"), l("rule/y", sup, "rule/z")}},
			loop(l("rule/z", sup, "rule/x"), "rule/z", "rule/x", "rule/y", "rule/z")},
		{"a cycle made inside one call", LoopsIn{Add: []Link{l("rule/m", sup, "rule/n"), l("rule/n", sup, "rule/m")}},
			loopAt(1, l("rule/n", sup, "rule/m"), "rule/n", "rule/m", "rule/n")},
		{"an acyclic chain passes", LoopsIn{Add: []Link{l("rule/d", sup, "rule/a")}, Live: []Link{l("rule/a", sup, "rule/b"), l("rule/b", sup, "rule/c")}},
			LoopsOut{}},
		{"see_also both ways passes", LoopsIn{Add: []Link{l("rule/b", "see_also", "rule/a")}, Live: []Link{l("rule/a", "see_also", "rule/b")}},
			LoopsOut{}},
		{"a live edge into another project is not followed", LoopsIn{Add: []Link{l("rule/a", sup, "rule/b")}, Live: []Link{{S: "rule/b", P: sup, O: "rule/a", OProject: "B"}}},
			LoopsOut{}},
		{"a cycle past the depth bound is not seen", LoopsIn{Depth: 2, Add: []Link{l("rule/a", sup, "rule/b")},
			Live: []Link{l("rule/b", sup, "rule/c"), l("rule/c", sup, "rule/d"), l("rule/d", sup, "rule/a")}},
			LoopsOut{}},
		{"the same cycle within the bound", LoopsIn{Depth: 3, Add: []Link{l("rule/a", sup, "rule/b")},
			Live: []Link{l("rule/b", sup, "rule/c"), l("rule/c", sup, "rule/d"), l("rule/d", sup, "rule/a")}},
			loop(l("rule/a", sup, "rule/b"), "rule/a", "rule/b", "rule/c", "rule/d", "rule/a")},
		{"a live see_also edge is no supersedes step", LoopsIn{Add: []Link{l("rule/a", sup, "rule/b")}, Live: []Link{l("rule/b", "see_also", "rule/a")}},
			LoopsOut{}},
		{"a see_also add over a live supersedes edge passes", LoopsIn{Add: []Link{l("rule/a", "see_also", "rule/b")}, Live: []Link{l("rule/b", sup, "rule/a")}},
			LoopsOut{}},
		{"the default bound sees a way back of LoopDepth edges", LoopsIn{Add: []Link{close0}, Live: atBound},
			loop(close0, atBoundPath...)},
		{"the default bound misses a way back of LoopDepth+1 edges", LoopsIn{Add: []Link{close0}, Live: pastBound},
			LoopsOut{}},
	} {
		if got := linkLoops(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
