// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)

func TestKeep(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KeepIn
		want KeepOut
	}{
		{"no bound keeps", KeepIn{Time: t0}, KeepOut{true}},
		{"no time keeps", KeepIn{Since: t0}, KeepOut{true}},
		{"neither keeps", KeepIn{}, KeepOut{true}},
		{"older is dropped", KeepIn{Since: t0, Time: t0.Add(-time.Second)}, KeepOut{false}},
		{"at the bound is kept", KeepIn{Since: t0, Time: t0}, KeepOut{true}},
		{"newer is kept", KeepIn{Since: t0, Time: t0.Add(time.Second)}, KeepOut{true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Keep(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PlanIn
		want PlanOut
	}{
		{"a new file is read from the start", PlanIn{Size: 100}, PlanOut{Read, Cursor{}}},
		{"an empty new file is read (nothing)", PlanIn{}, PlanOut{Read, Cursor{}}},
		{"grown: read from the cursor", PlanIn{Size: 150, Cursor: Cursor{90, 100}}, PlanOut{Read, Cursor{90, 100}}},
		{"as long as it was read to: unchanged", PlanIn{Size: 100, Cursor: Cursor{90, 100}}, PlanOut{Unchanged, Cursor{90, 100}}},
		{"shrank: read again from the start", PlanIn{Size: 50, Cursor: Cursor{90, 100}}, PlanOut{Read, Cursor{}}},
		{"too far behind for the caller", PlanIn{Size: 1000, Cursor: Cursor{100, 100}, MaxBehind: 500}, PlanOut{Behind, Cursor{100, 100}}},
		{"exactly the bound behind is read", PlanIn{Size: 600, Cursor: Cursor{100, 100}, MaxBehind: 500}, PlanOut{Read, Cursor{100, 100}}},
		{"no bound reads any backlog", PlanIn{Size: 1 << 40, Cursor: Cursor{100, 100}}, PlanOut{Read, Cursor{100, 100}}},
		{"shrank and the rewrite is past the bound", PlanIn{Size: 80, Cursor: Cursor{90, 100}, MaxBehind: 50}, PlanOut{Behind, Cursor{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Plan(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestList(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ListIn
		want ListOut
	}{
		{"nothing", ListIn{}, ListOut{Paths: []string{}}},
		{"newest first", ListIn{Files: []File{{"a", t0, false}, {"b", t0.Add(time.Hour), false}, {"c", t0.Add(time.Minute), false}}},
			ListOut{[]string{"b", "c", "a"}}},
		{"a directory is dropped", ListIn{Files: []File{{"d", t0, true}, {"a", t0, false}}}, ListOut{[]string{"a"}}},
		{"older than Since is dropped", ListIn{Since: t0, Files: []File{{"old", t0.Add(-time.Second), false}, {"new", t0, false}}}, ListOut{[]string{"new"}}},
		{"a repeated path is listed once", ListIn{Files: []File{{"a", t0, false}, {"b", t0.Add(time.Second), false}, {"a", t0, false}}}, ListOut{[]string{"b", "a"}}},
		{"one time keeps the order matched", ListIn{Files: []File{{"z", t0, false}, {"y", t0, false}, {"x", t0, false}}}, ListOut{[]string{"z", "y", "x"}}},
		{"a dropped directory does not hide the file of that path", ListIn{Files: []File{{"a", t0, true}, {"a", t0, false}}}, ListOut{[]string{"a"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := List(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestQuiet(t *testing.T) {
	for _, c := range []struct {
		name string
		in   QuietIn
		want time.Time
	}{
		{"a round waits for the exchanges to stop growing", QuietIn{Now: t0, After: 5 * time.Minute}, t0.Add(-5 * time.Minute)},
		{"a drain takes every exchange", QuietIn{Now: t0, Drain: true, After: 5 * time.Minute}, time.Time{}},
		{"no wait is now", QuietIn{Now: t0}, t0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Quiet(c.in).Cutoff; !got.Equal(c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}

func TestSplit(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SplitIn
		want SplitOut
	}{
		{"no items", SplitIn{Items: 0, Workers: 2, Batch: 1}, SplitOut{}},
		{"one worker one item", SplitIn{Items: 1, Workers: 1, Batch: 1}, SplitOut{[]Span{{0, 1}}}},
		{"one worker takes one batch of many", SplitIn{Items: 5, Workers: 1, Batch: 1}, SplitOut{[]Span{{0, 1}}}},
		{"more workers than items", SplitIn{Items: 2, Workers: 4, Batch: 1}, SplitOut{[]Span{{0, 1}, {1, 2}}}},
		{"the last span is short", SplitIn{Items: 5, Workers: 3, Batch: 2}, SplitOut{[]Span{{0, 2}, {2, 4}, {4, 5}}}},
		{"no workers", SplitIn{Items: 3, Workers: 0, Batch: 1}, SplitOut{}},
		{"a batch past the items", SplitIn{Items: 3, Workers: 2, Batch: 10}, SplitOut{[]Span{{0, 3}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Split(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
