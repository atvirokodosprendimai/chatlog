// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestSweepSelect(t *testing.T) {
	now := t0.Add(4 * 24 * time.Hour)
	minAge := 3 * 24 * time.Hour
	for _, c := range []struct {
		name string
		in   SweepSelectIn
		want SweepSelectOut
	}{
		{"stale and old enough, by project in name order", SweepSelectIn{Now: now, MinAge: minAge, Notes: []SweepNote{
			{Key: "now/old", Project: "p", Stale: true, Time: t0},
			{Key: "now/g", Project: "global", Stale: true, Time: t0},
			{Key: "now/s", Project: "[526abcd]", Stale: true, Time: t0},
			{Key: "now/old2", Project: "p", Stale: true, Time: t0}}},
			SweepSelectOut{[]ProjectKeys{{"[526abcd]", []string{"now/s"}}, {"global", []string{"now/g"}}, {"p", []string{"now/old", "now/old2"}}}}},
		{"a stale note younger than the bound is kept", SweepSelectIn{Now: now, MinAge: minAge, Notes: []SweepNote{{Key: "now/y", Project: "p", Stale: true, Time: t0.Add(2 * 24 * time.Hour)}}}, SweepSelectOut{}},
		{"a note not stale is kept", SweepSelectIn{Now: now, MinAge: minAge, Notes: []SweepNote{{Key: "rule/x", Project: "p", Time: t0}}}, SweepSelectOut{}},
		{"exactly the bound old is taken", SweepSelectIn{Now: now, MinAge: minAge, Notes: []SweepNote{{Key: "now/e", Project: "p", Stale: true, Time: t0.Add(24 * time.Hour)}}},
			SweepSelectOut{[]ProjectKeys{{"p", []string{"now/e"}}}}},
		{"no notes", SweepSelectIn{Now: now, MinAge: minAge}, SweepSelectOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SweepSelect(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestSweepLine(t *testing.T) {
	one := []ProjectKeys{{Project: "p", Keys: []string{"now/a"}}}
	for _, c := range []struct {
		name string
		in   SweepLineIn
		want SweepLineOut
	}{
		{"swept, no skipped", SweepLineIn{N: 1, Projects: one}, SweepLineOut{"swept 1 p: 1"}},
		{"swept, skipped named", SweepLineIn{N: 1, Projects: one, Skipped: 2}, SweepLineOut{"swept 1 p: 1 skipped 2 held (a lock or live children)"}},
		{"dry, nothing", SweepLineIn{Dry: true}, SweepLineOut{"dry 0 "}},
		{"dry, only skipped", SweepLineIn{Dry: true, Skipped: 1}, SweepLineOut{"dry 0 skipped 1 held (a lock or live children)"}},
		{"several projects", SweepLineIn{Dry: true, N: 3, Projects: []ProjectKeys{{"[526abcd]", []string{"a"}}, {"global", []string{"b"}}, {"p", []string{"c"}}}},
			SweepLineOut{"dry 3 [526abcd]: 1 global: 1 p: 1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SweepLine(c.in); got != c.want {
				t.Fatalf("got %q want %q", got.Line, c.want.Line)
			}
		})
	}
}
