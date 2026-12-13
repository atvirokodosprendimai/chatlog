// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func TestTailPick(t *testing.T) {
	for _, c := range []struct {
		name string
		in   TailPickIn
		want TailPickOut
	}{
		{"the first fits", TailPickIn{Text: "abc", Budget: 10}, TailPickOut{Text: "abc", Used: 3}},
		{"a later one that overflows ends the page", TailPickIn{Text: "abc", Budget: 10, Have: 1, Used: 8}, TailPickOut{Stop: true}},
		{"a later one that fills the budget exactly stays", TailPickIn{Text: "abc", Budget: 10, Have: 1, Used: 7}, TailPickOut{Text: "abc", Used: 10}},
		{"the newest alone is cut to the budget", TailPickIn{Text: "abcdef", Budget: 4}, TailPickOut{Text: "abcd", Used: 4}},
		{"the cut never splits a character", TailPickIn{Text: "abé", Budget: 3}, TailPickOut{Text: "ab", Used: 2}},
		{"a zero budget keeps nothing of the newest", TailPickIn{Text: "x"}, TailPickOut{}},
		{"an oversized later one ends the page, not cut", TailPickIn{Text: "abcdef", Budget: 4, Have: 2, Used: 1}, TailPickOut{Stop: true}},
		{"an empty text always fits", TailPickIn{Budget: 4, Have: 2, Used: 4}, TailPickOut{Used: 4}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := TailPick(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
