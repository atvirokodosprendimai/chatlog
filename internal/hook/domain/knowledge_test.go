// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
	"testing"
)

func TestKnowMode(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KnowModeIn
		want KnowModeOut
	}{
		{"auto in an SDK session", KnowModeIn{"", "sdk-cli"}, KnowModeOut{On: true}},
		{"auto in an interactive session", KnowModeIn{"auto", "cli"}, KnowModeOut{}},
		{"on", KnowModeIn{" ON ", "cli"}, KnowModeOut{On: true}},
		{"yes", KnowModeIn{"yes", ""}, KnowModeOut{On: true}},
		{"off", KnowModeIn{"off", "sdk-cli"}, KnowModeOut{}},
		{"0", KnowModeIn{"0", "sdk-cli"}, KnowModeOut{}},
		{"an unknown word is said and off", KnowModeIn{"maybe", "sdk-cli"}, KnowModeOut{Unknown: "maybe"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KnowMode(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestKnowText(t *testing.T) {
	items := func(n int) []string {
		var s []string
		for i := range n {
			s = append(s, fmt.Sprintf("k%d", i))
		}
		return s
	}
	for _, c := range []struct {
		name string
		in   KnowTextIn
		want string
	}{
		{"none", KnowTextIn{}, ""},
		{"two", KnowTextIn{Items: items(2), First: t0}, KnowHeader + "\nk0\nk1"},
		{"exactly the most", KnowTextIn{Items: items(KnowMax), First: t0}, KnowHeader + "\n" + strings.Join(items(KnowMax), "\n")},
		{"past the most the rest are counted", KnowTextIn{Items: items(KnowMax + 2), First: t0},
			KnowHeader + "\n" + strings.Join(items(KnowMax), "\n") + "\nand 2 more: kv_read changed_since 2026-11-08T09:00:05Z"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KnowText(c.in).Text; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestValidSession(t *testing.T) {
	for _, c := range []struct {
		name string
		id   string
		want bool
	}{
		{"a uuid", "0a1b-2C3d", true},
		{"empty", "", false},
		{"a slash", "a/b", false},
		{"dots", "..", false},
		{"too long", strings.Repeat("a", 129), false},
		{"longest", strings.Repeat("a", 128), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ValidSession(ValidSessionIn{c.id}).OK; got != c.want {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}

func TestCursor(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want CursorOut
	}{
		{"an offset", "123\n", CursorOut{123, true}},
		{"zero", "0", CursorOut{0, true}},
		{"negative", "-1", CursorOut{}},
		{"not a number", "x", CursorOut{}},
		{"empty", "", CursorOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ParseCursor(CursorIn{c.in}); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
	if got := CursorText(42); got != "42\n" || !ParseCursor(CursorIn{got}).OK {
		t.Errorf("the text of an offset %q does not read back", got)
	}
}

func TestNext(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NextIn
		want int64
	}{
		{"nothing read, the file is longer", NextIn{Off: 3, Size: 5}, 3},
		{"nothing read, the file was replaced by a shorter", NextIn{Off: 10, Size: 5}, 5},
		{"two finished lines", NextIn{Off: 10, From: 10, N: 12, Read: true, LineLens: []int{3, 4}, ReadMax: 100}, 19},
		{"a short read with no finished line stays", NextIn{Off: 10, From: 10, N: 2, Read: true, ReadMax: 8}, 10},
		{"a full read with no finished line is skipped whole", NextIn{Off: 100, From: 100, N: 8, Read: true, ReadMax: 8}, 108},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Next(c.in).Next; got != c.want {
				t.Errorf("%d, want %d", got, c.want)
			}
		})
	}
}
