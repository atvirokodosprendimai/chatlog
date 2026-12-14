// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func TestUsesLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UsesLineIn
		want UsesLineOut
	}{
		{"projects read", UsesLineIn{Uses: []string{"A", "C"}}, UsesLineOut{Line: "uses: [A, C]"}},
		{"names that are no project", UsesLineIn{Unknown: []string{"billng"}}, UsesLineOut{Line: "uses: [] unknown: [billng]"}},
		{"both", UsesLineIn{Uses: []string{"A"}, Unknown: []string{"x", "y"}}, UsesLineOut{Line: "uses: [A] unknown: [x, y]"}},
		{"none", UsesLineIn{}, UsesLineOut{Line: "uses: []"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := UsesLine(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestStaleRule(t *testing.T) {
	for _, c := range []struct {
		name string
		in   StaleRuleIn
		want StaleRuleOut
	}{
		{"no stale prefix: only an expiry", StaleRuleIn{StaleAfter: "7d", Records: []string{"r/"}},
			StaleRuleOut{Text: "a past expires_at (a note goes stale only when it carries an expiry)"}},
		{"stale prefixes", StaleRuleIn{Stale: []string{"a/", "b/"}, StaleAfter: "7d"},
			StaleRuleOut{Text: "a past expires_at, or a key under a/, b/ over 7d"}},
		{"stale prefixes and records that never", StaleRuleIn{Stale: []string{"a/"}, StaleAfter: "12h", Records: []string{"r/", "s/"}},
			StaleRuleOut{Text: "a past expires_at, or a key under a/ over 12h (r/, s/ never)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := StaleRule(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestByMeaning(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ByMeaningIn
		want ByMeaningOut
	}{
		{"each value with its meaning", ByMeaningIn{By: []string{"owner", "me", "src"}, Sep: ", ", Meanings: []string{"the user", "you", "a pointer"}},
			ByMeaningOut{Text: "owner the user, me you, src a pointer"}},
		{"another separator", ByMeaningIn{By: []string{"o", "m"}, Sep: "; ", Meanings: []string{"x", "y"}}, ByMeaningOut{Text: "o x; m y"}},
		{"fewer values than meanings: the rest dropped", ByMeaningIn{By: []string{"owner"}, Sep: ", ", Meanings: []string{"x", "y", "z"}}, ByMeaningOut{Text: "owner x"}},
		{"no meanings", ByMeaningIn{By: []string{"owner"}, Sep: ", "}, ByMeaningOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ByMeaning(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
