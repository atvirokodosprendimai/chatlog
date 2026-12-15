// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

func TestUsesNames(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UsesNamesIn
		want UsesNamesOut
	}{
		{"commas and spaces", UsesNamesIn{Value: "a, b  c,d\ne", Max: 20}, UsesNamesOut{Names: []string{"a", "b", "c", "d", "e"}}},
		{"an empty note", UsesNamesIn{Max: 20}, UsesNamesOut{}},
		{"exactly the cap", UsesNamesIn{Value: "a b", Max: 2}, UsesNamesOut{Names: []string{"a", "b"}}},
		{"past the cap", UsesNamesIn{Value: "a b c d", Max: 2}, UsesNamesOut{Names: []string{"a", "b"}, Note: "+2 more names not read: a uses note reads its first 2"}},
		{"a zero cap reads none", UsesNamesIn{Value: "a", Max: 0}, UsesNamesOut{Note: "+1 more names not read: a uses note reads its first 0"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := UsesNames(c.in)
			if !slices.Equal(got.Names, c.want.Names) || got.Note != c.want.Note {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestUsesPick(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UsesPickIn
		want UsesPickOut
	}{
		{"a known project", UsesPickIn{Key: keyA, Found: true}, UsesPickOut{Kind: UsesKeep}},
		{"a refusal is an unknown name", UsesPickIn{Refused: true}, UsesPickOut{Kind: UsesUnknown}},
		{"a refusal beats a scope", UsesPickIn{Refused: true, Key: "*"}, UsesPickOut{Kind: UsesUnknown}},
		{"all is skipped", UsesPickIn{Key: "*", Found: true}, UsesPickOut{Kind: UsesSkip}},
		{"global is skipped", UsesPickIn{Key: "global", Found: true}, UsesPickOut{Kind: UsesSkip}},
		{"a project named already is skipped", UsesPickIn{Key: keyA, Found: true, Seen: true}, UsesPickOut{Kind: UsesSkip}},
		{"a word no project is known by", UsesPickIn{Key: "nosuch"}, UsesPickOut{Kind: UsesUnknown}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := UsesPick(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
