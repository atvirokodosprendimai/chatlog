// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"testing"
	"time"
)

func TestOwedText(t *testing.T) {
	if got := OwedText(OwedTextIn{At: t0.In(eet), Text: "x"}).Text; got != "denied at 2026-11-08T09:00:05Z: x" {
		t.Errorf("%q", got)
	}
}

func TestOwedJoin(t *testing.T) {
	for _, c := range []struct {
		name string
		in   OwedJoinIn
		want string
	}{
		{"nothing before", OwedJoinIn{Text: "cc", Max: 8}, "cc"},
		{"fits", OwedJoinIn{Prev: "aa", Text: "bb", Max: 8}, "aa\nbb"},
		{"past the cap the oldest line goes", OwedJoinIn{Prev: "aaaa\nbbbb", Text: "cc", Max: 8}, "bbbb\ncc"},
		{"the newest text is kept even when it is over the cap", OwedJoinIn{Prev: "aa\nbb", Text: "cccccccccc", Max: 4}, "cccccccccc"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := OwedJoin(c.in).Text; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestOwedFresh(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		text string
		want OwedFreshOut
	}{
		{"nothing", "", OwedFreshOut{}},
		{"fresh with its lines under it", "denied at 2026-11-08T11:00:00Z: a\nsecond", OwedFreshOut{"denied at 2026-11-08T11:00:00Z: a\nsecond", 0}},
		{"an old text goes with its lines, the newer stays", "denied at 2026-11-07T00:00:00Z: old\nold2\ndenied at 2026-11-08T11:30:00Z: new",
			OwedFreshOut{"denied at 2026-11-08T11:30:00Z: new", 1}},
		{"lines above the first mark have no time and stay", "orphan\ndenied at 2026-11-08T11:00:00Z: a", OwedFreshOut{"orphan\ndenied at 2026-11-08T11:00:00Z: a", 0}},
		{"a stamp that does not read stays", "denied at nope: x", OwedFreshOut{"denied at nope: x", 0}},
		{"exactly the age limit stays", "denied at 2026-11-08T00:00:00Z: x", OwedFreshOut{"denied at 2026-11-08T00:00:00Z: x", 0}},
		{"a second past the age limit goes", "denied at 2026-11-07T23:59:59Z: x", OwedFreshOut{"", 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := OwedFresh(OwedFreshIn{c.text, now}); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestFired(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FiredIn
		want string
	}{
		{"a note that acted", FiredIn{Action: "say", Hash: "ab12", Count: 3}, "say key=ab12 count=3"},
		{"a rag that found keys", FiredIn{Action: "rag", Hash: "ab12", Count: 1, Found: 2, HasFound: true}, "rag key=ab12 count=1 found=2"},
		{"a rag that found none says so", FiredIn{Action: "miss", Hash: "ab12", HasFound: true}, "miss key=ab12 count=0 found=0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Fired(c.in).Input; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
