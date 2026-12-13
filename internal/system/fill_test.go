// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package system

import (
	"slices"
	"testing"
)

func TestFill(t *testing.T) {
	vars := map[string]string{"count": "3", "key": "k{count}", "a_1": "A"}
	for _, c := range []struct {
		in, want string
		unknown  []string
	}{
		{"x{count}y {key}", "x3y k{count}", nil},
		{"{count:counter} and {a_1:flag}", "3 and A", nil},
		{"{{count}} {{ }}", "{count} { }", nil},
		{`{"json": 1} { count} {} {1x}`, `{"json": 1} { count} {} {1x}`, nil},
		{"{who} {who:hook} {zz}", "{who} {who:hook} {zz}", []string{"who", "zz"}},
		{"open { brace", "open { brace", nil},
		{"tail {", "tail {", nil},
	} {
		out := Fill(FillIn{Text: c.in, Vars: vars})
		if out.Text != c.want || !slices.Equal(out.Unknown, c.unknown) {
			t.Errorf("Fill(%q) = %q %q, want %q %q", c.in, out.Text, out.Unknown, c.want, c.unknown)
		}
	}
}
