// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestKvPlanCheck(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	plan := func(f func(*KvPlanIn)) KvPlanIn {
		in := KvPlanIn{Project: "p1", LockRoot: "lock", Now: now}
		f(&in)
		return in
	}
	none := map[string]string{}
	for _, c := range []struct {
		name string
		in   KvPlanIn
		want KvPlanOut
	}{
		{"set keys come out sorted", plan(func(in *KvPlanIn) { in.Set = map[string]string{"b/x": "1", "a/y": "2"} }),
			KvPlanOut{Keys: []string{"a/y", "b/x"}, Expires: none}},
		{"a del only has no set keys", plan(func(in *KvPlanIn) { in.Del = []string{"a/x"} }), KvPlanOut{Expires: none}},
		{"a value over the soft bound warns", plan(func(in *KvPlanIn) { in.Set = map[string]string{"a/long": strings.Repeat("x", 201)} }),
			KvPlanOut{Keys: []string{"a/long"}, Expires: none, Warnings: []string{"a/long: 201 bytes, over 200: split it, or point to where it lies"}}},
		{"a bad key and a bad value are both named", plan(func(in *KvPlanIn) { in.Set = map[string]string{"a b": ""} }),
			KvPlanOut{Reasons: []string{`key "a b": no spaces`, `key "a b": an empty value; a key goes with del`}, Joined: true}},
		{"a bad value alone", plan(func(in *KvPlanIn) { in.Set = map[string]string{"a/x": "l1\nl2"} }),
			KvPlanOut{Reasons: []string{`key "a/x": one line`}, Joined: true}},
		{"a key set under two spellings", plan(func(in *KvPlanIn) {
			in.Project = "global"
			in.Set = map[string]string{"a/x": "1", "global/a/x": "2"}
		}), KvPlanOut{Reasons: []string{`key "global/a/x": the same note as another key of set (one spelling with global/, one without); name it once`}}},
		{"the same key in a project and in global/ is two notes", plan(func(in *KvPlanIn) { in.Set = map[string]string{"a/x": "1", "global/a/x": "2"} }),
			KvPlanOut{Keys: []string{"a/x", "global/a/x"}, Expires: none}},
		{"a del with a bad key", plan(func(in *KvPlanIn) { in.Del = []string{"a b"} }), KvPlanOut{Reasons: []string{`key "a b": no spaces`}}},
		{"a key both set and deleted", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Del = []string{"a/x"}
		}), KvPlanOut{Reasons: []string{`key "a/x": both set and deleted`}}},
		{"a counter with a bad key", plan(func(in *KvPlanIn) { in.Inc = map[string]int64{"c n": 1} }),
			KvPlanOut{Reasons: []string{`key "c n": no spaces`}, Prefix: "inc"}},
		{"a counter delta of zero", plan(func(in *KvPlanIn) { in.Inc = map[string]int64{"c/n": 0} }),
			KvPlanOut{Reasons: []string{`inc "c/n": a delta of 0 changes nothing`}}},
		{"a key both counted and set", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"c/n": "1"}
			in.Inc = map[string]int64{"c/n": 1}
		}), KvPlanOut{Reasons: []string{`key "c/n": both counted (inc or dec) and set or deleted; a reset is a set`}}},
		{"a counter alone passes", plan(func(in *KvPlanIn) { in.Inc = map[string]int64{"c/n": -2} }), KvPlanOut{Expires: none}},
		{"a body without its head", plan(func(in *KvPlanIn) { in.Body = map[string]string{"a/x": "text"} }),
			KvPlanOut{Reasons: []string{"body.a/x: the key is not in set; a body goes with a head (the set value, what a reader and the search see)"}}},
		{"a body over the bound", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Body = map[string]string{"a/x": strings.Repeat("b", 8193)}
		}), KvPlanOut{Reasons: []string{"body.a/x: 8193 bytes, over 8192: keep the rest where it lies and point to it"}}},
		{"a body that is no UTF-8", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Body = map[string]string{"a/x": "\xff"}
		}), KvPlanOut{Reasons: []string{"body.a/x: not valid text (UTF-8, no NUL)"}}},
		{"a body with a NUL", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Body = map[string]string{"a/x": "a\x00b"}
		}), KvPlanOut{Reasons: []string{"body.a/x: not valid text (UTF-8, no NUL)"}}},
		{"an empty body is an explicit drop", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Body = map[string]string{"a/x": ""}
		}), KvPlanOut{Keys: []string{"a/x"}, Expires: none}},
		{"an expiry of a key not in set", plan(func(in *KvPlanIn) { in.Expires = map[string]string{"a/x": "1h"} }),
			KvPlanOut{Reasons: []string{"expires.a/x: the key is not in set"}}},
		{"an expiry on a lock note", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"lock/a": "append"}
			in.Expires = map[string]string{"lock/a": "1h"}
		}), KvPlanOut{Reasons: []string{"expires.lock/a: a lock note never goes stale (docs/kv-lock.md); remove it with chatlog kv unlock"}}},
		{"an expiry", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Expires = map[string]string{"a/x": "12h"}
		}), KvPlanOut{Keys: []string{"a/x"}, Expires: map[string]string{"a/x": "2026-11-13T00:00:00.000000000Z"}}},
		{"an expiry not in the future", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": "1"}
			in.Expires = map[string]string{"a/x": "0s"}
		}), KvPlanOut{Reasons: []string{`expires.a/x: "0s" is not in the future`}}},
		{"an if_absent with a bad key", plan(func(in *KvPlanIn) { in.IfAbsent = []string{"a b"} }),
			KvPlanOut{Reasons: []string{`key "a b": no spaces`}, Prefix: "if_absent"}},
		{"an if_value with a bad key", plan(func(in *KvPlanIn) { in.IfValue = map[string]string{"a b": "v"} }),
			KvPlanOut{Reasons: []string{`key "a b": no spaces`}, Prefix: "if_value"}},
		{"an if_value that expects nothing", plan(func(in *KvPlanIn) { in.IfValue = map[string]string{"a/x": ""} }),
			KvPlanOut{Reasons: []string{"if_value.a/x: the expected value is empty; a key that must not exist goes in if_absent"}}},
		{"conditions that hold", plan(func(in *KvPlanIn) {
			in.IfAbsent = []string{"a/x"}
			in.IfValue = map[string]string{"a/y": "v"}
		}), KvPlanOut{Expires: none}},
		{"the first refusal wins: a bad set value before a bad del", plan(func(in *KvPlanIn) {
			in.Set = map[string]string{"a/x": ""}
			in.Del = []string{"a b"}
		}), KvPlanOut{Reasons: []string{`key "a/x": an empty value; a key goes with del`}, Joined: true}},
	} {
		if got := KvPlanCheck(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvConditions(t *testing.T) {
	live := KvHeld{Found: true, Live: true, Value: "v", At: "T1", Whose: "p1"}
	other := KvHeld{Found: true, Live: true, Value: "w", At: "T1", Whose: "p1"}
	gone := KvHeld{Found: true, Value: "v", At: "T2", Whose: "p1"}
	for _, c := range []struct {
		name string
		in   KvCondIn
		want KvCondOut
	}{
		{"nothing asked", KvCondIn{}, KvCondOut{}},
		{"if_absent on a key never written", KvCondIn{IfAbsent: []string{"k/a"}}, KvCondOut{}},
		{"if_absent on a deleted key", KvCondIn{IfAbsent: []string{"k/a"}, Held: map[string]KvHeld{"k/a": gone}}, KvCondOut{}},
		{"if_absent on a live key", KvCondIn{IfAbsent: []string{"k/a"}, Held: map[string]KvHeld{"k/a": live}},
			KvCondOut{Fails: []string{`if_absent "k/a": exists, value "v", written T1 in project p1`}}},
		{"if_value on a key never written", KvCondIn{IfValue: map[string]string{"k/a": "v"}},
			KvCondOut{Fails: []string{`if_value "k/a": expected "v", but the key was never written`}}},
		{"if_value on a deleted key", KvCondIn{IfValue: map[string]string{"k/a": "v"}, Held: map[string]KvHeld{"k/a": gone}},
			KvCondOut{Fails: []string{`if_value "k/a": expected "v", but the key was deleted T2 in project p1`}}},
		{"if_value on another value", KvCondIn{IfValue: map[string]string{"k/a": "v"}, Held: map[string]KvHeld{"k/a": other}},
			KvCondOut{Fails: []string{`if_value "k/a": expected "v", current value "w", written T1 in project p1`}}},
		{"if_value on the same value", KvCondIn{IfValue: map[string]string{"k/a": "v"}, Held: map[string]KvHeld{"k/a": live}}, KvCondOut{}},
		{"every failure is named, if_absent first, each sorted", KvCondIn{
			IfAbsent: []string{"k/b", "k/a"},
			IfValue:  map[string]string{"k/d": "v", "k/c": "v"},
			Held:     map[string]KvHeld{"k/a": live, "k/b": live, "k/c": other},
		}, KvCondOut{Fails: []string{
			`if_absent "k/a": exists, value "v", written T1 in project p1`,
			`if_absent "k/b": exists, value "v", written T1 in project p1`,
			`if_value "k/c": expected "v", current value "w", written T1 in project p1`,
			`if_value "k/d": expected "v", but the key was never written`,
		}}},
	} {
		if got := KvConditions(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvNewProject(t *testing.T) {
	const want = "new project my-fleet: no alias, key or path knew it; created as this caller's own (chatlog project ls)"
	for _, c := range []struct {
		name string
		in   KvNewProjectIn
		want KvNewProjectOut
	}{
		{"an own word nothing knew, a note lands there", KvNewProjectIn{Name: "my-fleet", IsWord: true, Lands: true}, KvNewProjectOut{Warning: want}},
		{"the same word once a note is there", KvNewProjectIn{Name: "my-fleet", IsWord: true, KnownBefore: true, Lands: true}, KvNewProjectOut{}},
		{"a word whose form says what it is (a sha, a path, a key)", KvNewProjectIn{Name: "work/sub", Lands: true}, KvNewProjectOut{}},
		{"a write of global/ keys only", KvNewProjectIn{Name: "my-fleet", IsWord: true}, KvNewProjectOut{}},
	} {
		if got := KvNewProject(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvLands(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvLandsIn
		want KvLandsOut
	}{
		{"nothing", KvLandsIn{Project: "p1"}, KvLandsOut{}},
		{"a set key", KvLandsIn{Project: "p1", Set: []string{"a/x"}}, KvLandsOut{Lands: true}},
		{"a del key", KvLandsIn{Project: "p1", Del: []string{"a/x"}}, KvLandsOut{Lands: true}},
		{"a counted key", KvLandsIn{Project: "p1", Inc: []string{"c/n"}}, KvLandsOut{Lands: true}},
		{"global/ keys only", KvLandsIn{Project: "p1", Set: []string{"global/a/x"}, Del: []string{"global/b"}, Inc: []string{"global/c/n"}}, KvLandsOut{}},
		{"one project key among global/ ones", KvLandsIn{Project: "p1", Set: []string{"global/a/x"}, Del: []string{"b/y"}}, KvLandsOut{Lands: true}},
		{"a write in project global lands in global", KvLandsIn{Project: "global", Set: []string{"a/x"}}, KvLandsOut{}},
	} {
		if got := KvLands(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvShadow(t *testing.T) {
	const want = "tool/x: shadows global/tool/x (live global value); write global/tool/x to change the shared note, or keep this as a project override"
	over := KvShadowKey{Key: "tool/x", Stored: "tool/x", Project: true, GlobalLive: true}
	for _, c := range []struct {
		name string
		in   KvShadowIn
		want KvShadowOut
	}{
		{"no keys", KvShadowIn{}, KvShadowOut{}},
		{"a new project key over a live global one", KvShadowIn{Keys: []KvShadowKey{over}}, KvShadowOut{Warnings: []string{want}}},
		{"a global/ write", KvShadowIn{Keys: []KvShadowKey{{Key: "global/tool/x", Stored: "tool/x", GlobalLive: true}}}, KvShadowOut{}},
		{"a project key with no global one", KvShadowIn{Keys: []KvShadowKey{{Key: "tool/x", Stored: "tool/x", Project: true}}}, KvShadowOut{}},
		{"the project already had its own live value", KvShadowIn{Keys: []KvShadowKey{{Key: "tool/x", Stored: "tool/x", Project: true, OwnLive: true, GlobalLive: true}}}, KvShadowOut{}},
		{"the global value was deleted", KvShadowIn{Keys: []KvShadowKey{{Key: "tool/x", Stored: "tool/x", Project: true}}}, KvShadowOut{}},
		{"one line per such key, in order", KvShadowIn{Keys: []KvShadowKey{
			{Key: "tool/y", Stored: "tool/y", Project: true, GlobalLive: true}, {Key: "tool/z", Stored: "tool/z"}, over,
		}}, KvShadowOut{Warnings: []string{
			"tool/y: shadows global/tool/y (live global value); write global/tool/y to change the shared note, or keep this as a project override", want,
		}}},
	} {
		if got := KvShadow(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
