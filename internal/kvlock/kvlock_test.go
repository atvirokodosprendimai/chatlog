// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvlock

import (
	"slices"
	"testing"
)

func TestKVLockKey(t *testing.T) {
	for _, c := range []struct {
		prefix  string
		project bool
		want    string
		bad     bool
	}{
		{"island/", false, "global/lock/island", false},
		{"island", false, "global/lock/island", false},
		{"global/", false, "global/lock/global", false},
		{"global/rule", false, "global/lock/global/rule", false},
		{"island/x", true, "lock/island/x", false},
		{"", false, "", true},
		{"/", false, "", true},
		{"a//b", false, "", true},
		{"/a", false, "", true},
		{"lock", false, "", true},
		{"lock/x", true, "", true},
		{"global/lock/x", false, "", true},
		{"global/lock", false, "", true},
		{"locker/x", false, "global/lock/locker/x", false},
	} {
		got, err := Key(c.prefix, c.project)
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("Key(%q, %v) = %q, %v; want %q, bad %v", c.prefix, c.project, got, err, c.want, c.bad)
		}
	}
}

func TestKVLockPrefixOf(t *testing.T) {
	for _, c := range []struct {
		key, prefix string
		global, ok  bool
	}{
		{"global/lock/island", "island", true, true},
		{"lock/island/x", "island/x", false, true},
		{"global/lock/global", "global", true, true},
		{"lock", "", false, false},
		{"lock/", "", false, false},
		{"locker/x", "", false, false},
		{"island/lock/x", "", false, false},
		{"global/rule/x", "", false, false},
	} {
		p, g, ok := PrefixOf(c.key)
		if p != c.prefix || g != c.global || ok != c.ok {
			t.Errorf("PrefixOf(%q) = %q, %v, %v; want %q, %v, %v", c.key, p, g, ok, c.prefix, c.global, c.ok)
		}
	}
}

func TestKVLockCandidatesAndUnlock(t *testing.T) {
	if got := Candidates("global/island/x"); !slices.Equal(got, []string{"global", "global/island", "global/island/x"}) {
		t.Errorf("Candidates = %v", got)
	}
	if got := Unlock("island", ""); got != "chatlog kv unlock island" {
		t.Errorf("Unlock global = %q", got)
	}
	if got := Unlock("island", "shop"); got != "chatlog kv unlock --project shop island" {
		t.Errorf("Unlock project = %q", got)
	}
}
