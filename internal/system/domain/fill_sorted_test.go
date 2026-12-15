// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

// TestFillUnknown: the names a caller did not give come back sorted, once, and the text keeps them as written.
func TestFillUnknown(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FillIn
		want FillOut
	}{
		{"sorted and once", FillIn{Text: "{zz} {who} {zz}"}, FillOut{Text: "{zz} {who} {zz}", Unknown: []string{"who", "zz"}}},
		{"a given var is not unknown", FillIn{Text: "{a} {b}", Vars: map[string]string{"a": "1"}}, FillOut{Text: "1 {b}", Unknown: []string{"b"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Fill(c.in)
			if got.Text != c.want.Text || !slices.Equal(got.Unknown, c.want.Unknown) {
				t.Errorf("Fill = %+v, want %+v", got, c.want)
			}
		})
	}
}
