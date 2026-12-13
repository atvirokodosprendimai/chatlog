// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"reflect"
	"testing"
)

// linkLoops is pure: the links of one call and the live supersedes edges in, the loops out. Keys are as the store
// qualifies them (a global key carries global/), so the table needs no store.
func TestLinkLoops(t *testing.T) {
	l := func(s, p, o string) Link { return Link{S: s, P: p, O: o} }
	sup := KVSupersedes
	loop := func(k Link, path ...string) LoopsOut { return LoopsOut{Refused: []Loop{{Link: k, Path: path}}} }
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
			loop(l("rule/n", sup, "rule/m"), "rule/n", "rule/m", "rule/n")},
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
	} {
		if got := linkLoops(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
