// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"testing"
	"time"
)

func TestRoleStale(t *testing.T) {
	const h = time.Hour
	for _, c := range []struct {
		name string
		in   RoleStaleIn
		want RoleStaleOut
	}{
		{"no stale prefix: nothing goes old", RoleStaleIn{Key: "now/x", Age: 99 * h, After: h}, RoleStaleOut{}},
		{"under a stale prefix and older", RoleStaleIn{Stale: []string{"now/"}, Key: "now/x", Age: 13 * h, After: 12 * h}, RoleStaleOut{Old: true}},
		{"exactly stale_after is not older", RoleStaleIn{Stale: []string{"now/"}, Key: "now/x", Age: 12 * h, After: 12 * h}, RoleStaleOut{}},
		{"a records prefix keeps it", RoleStaleIn{Stale: []string{"now/"}, Records: []string{"now/keep/"}, Key: "now/keep/x", Age: 99 * h, After: h}, RoleStaleOut{}},
		{"outside every stale prefix", RoleStaleIn{Stale: []string{"now/"}, Key: "rule/x", Age: 99 * h, After: h}, RoleStaleOut{}},
		{"the second stale prefix", RoleStaleIn{Stale: []string{"a/", "b/"}, Key: "b/x", Age: 2 * h, After: h}, RoleStaleOut{Old: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RoleStale(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRoleSearch(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RoleSearchIn
		want RoleSearchOut
	}{
		{"empty is every role", RoleSearchIn{}, RoleSearchOut{Valid: true}},
		{"any is every role", RoleSearchIn{Role: "any"}, RoleSearchOut{Valid: true}},
		{"user", RoleSearchIn{Role: "user"}, RoleSearchOut{Role: "user", Column: "words", Valid: true}},
		{"assistant", RoleSearchIn{Role: "assistant"}, RoleSearchOut{Role: "assistant", Column: "answer", Valid: true}},
		{"a word that is no role", RoleSearchIn{Role: "robot"}, RoleSearchOut{}},
		{"capitals are no role", RoleSearchIn{Role: "User"}, RoleSearchOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RoleSearch(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRoleMatch(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RoleMatchIn
		want RoleMatchOut
	}{
		{"no role: the words OR-ed", RoleMatchIn{Terms: []string{"a", "b"}}, RoleMatchOut{Match: `"a" OR "b"`}},
		{"user: in the words column", RoleMatchIn{Terms: []string{"a", "b"}, Role: "user"}, RoleMatchOut{Match: `{words} : ("a" OR "b")`}},
		{"assistant: in the answer column", RoleMatchIn{Terms: []string{"x"}, Role: "assistant"}, RoleMatchOut{Match: `{answer} : ("x")`}},
		{"any is no column", RoleMatchIn{Terms: []string{"a"}, Role: "any"}, RoleMatchOut{Match: `"a"`}},
		{"no words", RoleMatchIn{}, RoleMatchOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RoleMatch(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
