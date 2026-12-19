// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The recent part keeps the newest Keys keys, or every key of the window when the window holds more; the clock is the
// argument, the heads are values.
func TestPickRecent(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	start := now.Add(-20 * time.Minute)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	h := func(key string, m int) Head { return Head{Key: key, Project: "p", Changed: ago(m)} }
	// five keys, two in the window (1 and 10 min ago), three before it (30, 60, 90 min ago)
	five := []Head{h("now/c", 30), h("now/a", 1), h("known/e", 90), h("now/b", 10), h("task/d", 60)}
	many := []Head{}
	for i := range 6 { // six keys, all in the window
		many = append(many, h(fmt.Sprintf("now/k%d", i), i))
	}
	for _, c := range []struct {
		name  string
		in    PickRecentIn
		keys  string
		since time.Time
		rule  string
	}{
		{"fewer keys than Keys: all of them", PickRecentIn{Heads: five, Now: now, Minutes: 20, Keys: 200},
			"now/a now/b now/c task/d known/e", ago(90), RuleCount},
		{"exactly Keys keys", PickRecentIn{Heads: five, Now: now, Minutes: 20, Keys: 5},
			"now/a now/b now/c task/d known/e", ago(90), RuleCount},
		{"Keys above the window, below all", PickRecentIn{Heads: five, Now: now, Minutes: 20, Keys: 3},
			"now/a now/b now/c", ago(30), RuleCount},
		{"the window holds more than Keys: the window", PickRecentIn{Heads: many, Now: now, Minutes: 20, Keys: 4},
			"now/k0 now/k1 now/k2 now/k3 now/k4 now/k5", start, RuleWindow},
		{"the window holds exactly Keys: the window", PickRecentIn{Heads: five, Now: now, Minutes: 20, Keys: 2},
			"now/a now/b", start, RuleWindow},
		{"Keys 0: the window alone", PickRecentIn{Heads: five, Now: now, Minutes: 20},
			"now/a now/b", start, RuleWindow},
		{"Keys 0 and an empty window: nothing", PickRecentIn{Heads: five, Now: now.Add(time.Hour), Minutes: 20},
			"", now.Add(time.Hour - 20*time.Minute), RuleWindow},
		{"no heads", PickRecentIn{Now: now, Minutes: 20, Keys: 200}, "", start, RuleWindow},
		{"both window ends are in", PickRecentIn{Heads: []Head{h("now/end", 0), h("now/start", 20), h("now/out", 21)}, Now: now, Minutes: 20},
			"now/end now/start", start, RuleWindow},
		{"a change after Now is not counted", PickRecentIn{Heads: []Head{h("now/later", -1), h("now/a", 1)}, Now: now, Minutes: 20, Keys: 200},
			"now/a", start, RuleWindow},
		{"equal times: by key", PickRecentIn{Heads: []Head{h("now/z", 5), h("now/m", 5), h("now/a", 5), h("now/old", 40)}, Now: now, Minutes: 20, Keys: 2},
			"now/a now/m now/z", start, RuleWindow},
		{"equal times past the window: by key, cut at Keys", PickRecentIn{Heads: []Head{h("now/y", 40), h("now/x", 40), h("now/w", 40)}, Now: now, Minutes: 20, Keys: 2},
			"now/w now/x", ago(40), RuleCount},
		{"a key read twice is kept once", PickRecentIn{Heads: []Head{h("now/a", 1), h("now/a", 1), h("now/b", 30)}, Now: now, Minutes: 20, Keys: 200},
			"now/a now/b", ago(30), RuleCount},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := PickRecent(c.in)
			var keys []string
			for _, k := range got.Kept {
				keys = append(keys, k.Key)
			}
			if strings.Join(keys, " ") != c.keys || !got.Since.Equal(c.since) || got.Rule != c.rule {
				t.Fatalf("got %q since %s rule %s, want %q since %s rule %s", strings.Join(keys, " "), got.Since, got.Rule, c.keys, c.since, c.rule)
			}
		})
	}
}

// A deleted key counts by the time of its delete (its Changed), and a global key and a project key of the same bare name
// are two keys: the global one is named with global/ by the shell, and a project key of the name global/x is still told
// apart by its project.
func TestPickRecentDeletedAndGlobalKeys(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	in := PickRecentIn{Now: now, Minutes: 20, Keys: 3, Heads: []Head{
		{Key: "rule/x", Project: "p", Changed: now.Add(-2 * time.Minute)},
		{Key: "global/rule/x", Project: "global", Changed: now.Add(-2 * time.Minute)},
		{Key: "task/deleted", Project: "p", Changed: now.Add(-time.Minute)}, // written hours ago, deleted a minute ago
		{Key: "rule/old", Project: "p", Changed: now.Add(-3 * time.Hour)},
	}}
	want := []Head{in.Heads[2], in.Heads[1], in.Heads[0]}
	if got := PickRecent(in); !reflect.DeepEqual(got.Kept, want) || got.Rule != RuleWindow {
		t.Fatalf("got %+v", got)
	}
}
