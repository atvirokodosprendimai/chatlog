// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A listed prefix may carry a filter: `known/ fresh=72h linked=now/,waits/` loads a key written in the last 72 hours, or
// linked (either way) to a key under now/ or waits/; the rest is counted, not loaded. A plain prefix is read whole.
func TestAPrefixFilterParsesAndRefusesWhatItDoesNotKnow(t *testing.T) {
	p, f, err := ParsePrefix("known/ fresh=72h linked=now/,waits/")
	if err != nil || p != "known/" || f.Fresh != 72*time.Hour || strings.Join(f.Linked, "|") != "now/|waits/" || !f.On() {
		t.Fatalf("%q %+v %v", p, f, err)
	}
	if p, f, err := ParsePrefix("rule/"); err != nil || p != "rule/" || f.On() {
		t.Fatalf("a plain prefix: %q %+v %v", p, f, err)
	}
	if _, f, err := ParsePrefix("lesson/ fresh=3d"); err != nil || f.Fresh != 72*time.Hour {
		t.Fatalf("days: %+v %v", f, err)
	}
	for _, bad := range []string{"known/ fresh=soon", "known/ older=1h", "known/ linked=", "known/ fresh=-1h"} {
		if _, _, err := ParsePrefix(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
		if _, _, err := ParseListFile(strings.NewReader("prefix " + bad + "\n")); err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("list file line %q: %v", bad, err)
		}
	}
}

func TestTheFilterKeepsAFreshKeyAndALinkedOldOneAndDropsAnUnlinkedOldOne(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	notes := []store.KV{
		{Key: "known/fresh", Time: now.Add(-time.Hour)},
		{Key: "known/linked-out", Time: now.Add(-30 * 24 * time.Hour)},
		{Key: "known/linked-in", Time: now.Add(-30 * 24 * time.Hour)},
		{Key: "known/old", Time: now.Add(-30 * 24 * time.Hour)},
		{Key: "known/old-other-link", Time: now.Add(-30 * 24 * time.Hour)},
	}
	out := map[string][]store.Edge{"known/linked-out": {{P: "see_also", O: "now/chatjoin"}}, "known/old-other-link": {{P: "see_also", O: "rule/x"}}}
	in := map[string][]store.Edge{"known/linked-in": {{S: "global/waits/m", P: "see_also"}}}
	kept := keepFresh(notes, out, in, Filter{Fresh: 72 * time.Hour, Linked: []string{"now/", "waits/"}}, now)
	var got []string
	for _, k := range kept {
		got = append(got, k.Key)
	}
	if strings.Join(got, " ") != "known/fresh known/linked-out known/linked-in" {
		t.Fatalf("kept %v", got)
	}
}

func TestBuildLoadsAPlainPrefixWholeAndCountsWhatAFilterLeft(t *testing.T) {
	st := listStore(t)
	put(t, st, "webshop", map[string]string{"rule/a": "a", "rule/b": "b", "known/linked": "l", "known/old": "o", "now/task": "doing"}, nil)
	if err := st.KVLink(context.Background(), "webshop", []store.Link{{S: "known/linked", P: "see_also", O: "now/task"}}, nil); err != nil {
		t.Fatal(err)
	}
	l := List{Prefixes: []string{"rule/", "known/ fresh=72h linked=now/,waits/"}}
	r, err := Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Now().Add(30 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Content()
	for _, w := range []string{"rule/a: a", "rule/b: b", "known/linked: l", "1 older keys not loaded (kv_search or a scout for them)"} {
		if !strings.Contains(c, w) {
			t.Errorf("%q missing from\n%s", w, c)
		}
	}
	if strings.Contains(c, "known/old: o") {
		t.Errorf("an unlinked 30-day key was loaded:\n%s", c)
	}
	if got := r.Loaded(); !strings.Contains(got, "kv rule=2 known=1/2") {
		t.Errorf("loaded: %s", got)
	}
	if out := r.Outline(); !strings.Contains(out, "known/ (1 notes; 1 older keys not loaded") {
		t.Errorf("outline:\n%s", out)
	}
	// written an hour ago, every key is fresh: the filter loads all and leaves none
	r, err = Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Now().Add(time.Hour)})
	if err != nil || !strings.Contains(r.Loaded(), "known=2/2") || strings.Contains(r.Content(), "older keys") {
		t.Fatalf("all fresh: %v %s", err, r.Loaded())
	}
}
