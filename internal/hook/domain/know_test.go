// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestLinkedCap(t *testing.T) {
	keys := func(n int) []string {
		s := make([]string, n)
		for i := range s {
			s[i] = "k"
		}
		return s
	}
	for _, c := range []struct {
		name string
		in   LinkedCapIn
		want LinkedCapOut
	}{
		{"none", LinkedCapIn{Obj: "o"}, LinkedCapOut{}},
		{"exactly the most", LinkedCapIn{keys(LinkedMax), "o"}, LinkedCapOut{Keys: keys(LinkedMax)}},
		{"past the most", LinkedCapIn{keys(LinkedMax + 3), "obj"}, LinkedCapOut{keys(LinkedMax), "\n(+3 more: kv_read linked_to obj)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LinkedCap(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestBadRules(t *testing.T) {
	for _, c := range []struct {
		name string
		in   BadRulesIn
		want string
	}{
		{"all read", BadRulesIn{}, ""},
		{"two did not", BadRulesIn{[]string{"a/1", "b/2"}}, "kv rules NOT read (a pattern Go's regexp rejects, or the wrong shape; fix or delete): a/1 b/2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := BadRules(c.in).Line; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
