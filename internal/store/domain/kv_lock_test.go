// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestKvDelPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvDelPlanIn
		want KvDelPlanOut
	}{
		{"nothing", KvDelPlanIn{Project: "p1"}, KvDelPlanOut{Gone: map[string]bool{}, Adds: map[string]string{}}},
		{"dels, sets and counts by scope key", KvDelPlanIn{
			Project: "p1", Del: []string{"a/x", "global/a/y"}, Set: map[string]string{"a/z": "v"}, Incs: []string{"c/n"},
		}, KvDelPlanOut{
			Gone: map[string]bool{"p1\x00a/x": true, "\x00a/y": true},
			Adds: map[string]string{"p1\x00a/z": "v", "p1\x00c/n": ""},
		}},
		{"a set wins over a count of the same key", KvDelPlanIn{Project: "p1", Set: map[string]string{"c/n": "5"}, Incs: []string{"c/n"}},
			KvDelPlanOut{Gone: map[string]bool{}, Adds: map[string]string{"p1\x00c/n": "5"}}},
	} {
		if got := KvDelPlan(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvChildren(t *testing.T) {
	const tail = "; delete them in the same write or first, or keep it"
	for _, c := range []struct {
		name string
		in   KvChildrenIn
		want KvChildrenOut
	}{
		{"no child", KvChildrenIn{Stored: "a", Col: "p1"}, KvChildrenOut{}},
		{"a child the write deletes is not left", KvChildrenIn{Stored: "a", Col: "p1", Rows: []string{"a/x"}, Gone: map[string]bool{"p1\x00a/x": true}}, KvChildrenOut{}},
		{"a stored child that stays", KvChildrenIn{Stored: "a", Col: "p1", Rows: []string{"a/x", "a/y"}, Gone: map[string]bool{"p1\x00a/x": true}},
			KvChildrenOut{Why: "it heads 1 live key(s) left after this write: a/y" + tail}},
		{"a child the write sets or counts", KvChildrenIn{Stored: "a", Col: "p1", Adds: map[string]string{"p1\x00a/z": "v", "p1\x00c/n": ""}},
			KvChildrenOut{Why: "it heads 1 live key(s) left after this write: a/z" + tail}},
		{"a key of another scope or only the same name prefix is no child", KvChildrenIn{Stored: "a", Col: "p1", Adds: map[string]string{"\x00a/z": "v", "p1\x00ab/z": "v"}}, KvChildrenOut{}},
		{"stored and added, sorted, once", KvChildrenIn{Stored: "a", Col: "p1", Rows: []string{"a/y", "a/x"}, Adds: map[string]string{"p1\x00a/x": "v"}},
			KvChildrenOut{Why: "it heads 2 live key(s) left after this write: a/x, a/y" + tail}},
		{"spelled with global/ when the deleted key was", KvChildrenIn{Stored: "a", Col: "", Global: true, Rows: []string{"a/x"}},
			KvChildrenOut{Why: "it heads 1 live key(s) left after this write: global/a/x" + tail}},
		{"past three the count is told", KvChildrenIn{Stored: "a", Col: "p1", Rows: []string{"a/1", "a/2", "a/3", "a/4", "a/5"}},
			KvChildrenOut{Why: "it heads 5 live key(s) left after this write: a/1, a/2, a/3, ... (5 in all)" + tail}},
	} {
		if got := KvChildren(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
