// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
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
	for _, bad := range []string{"known/ fresh=soon", "known/ older=1h", "known/ linked=", "known/ linked=,,", "known/ fresh=-1h",
		"known/ fresh=0h", "known/ fresh=3d", "   "} {
		if _, _, err := ParsePrefix(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
		if _, _, err := ParseListFile(strings.NewReader("prefix "+bad+"\n"), system.Roles{}); err == nil || !strings.Contains(err.Error(), "line 1") {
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
		{Key: "known/edge-of-fresh", Time: now.Add(-72 * time.Hour)},
		{Key: "known/just-past", Time: now.Add(-72*time.Hour - time.Second)},
	}
	out := map[string][]store.Edge{"known/linked-out": {{P: "see_also", O: "now/chatjoin"}}, "known/old-other-link": {{P: "see_also", O: "rule/x"}}}
	in := map[string][]store.Edge{"known/linked-in": {{S: "global/waits/m", P: "see_also"}}}
	_, f, err := ParsePrefix("known/ fresh=72h linked=now/,global/waits/")
	if err != nil {
		t.Fatal(err)
	}
	kept := keepFresh(notes, out, in, f, now)
	var got []string
	for _, k := range kept {
		got = append(got, k.Key)
	}
	if strings.Join(got, " ") != "known/fresh known/linked-out known/linked-in known/edge-of-fresh" {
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
	// the wake an hour after the writes: every key is fresh, the filter loads all and leaves none
	r, err = Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Now().Add(time.Hour)})
	if err != nil || !strings.Contains(r.Loaded(), "known=2/2") || strings.Contains(r.Content(), "older keys") {
		t.Fatalf("all fresh: %v %s", err, r.Loaded())
	}
	// fresh alone, linked alone, a global linked= prefix, and an entry that does not parse, at Now+30d
	l = List{Prefixes: []string{"known/ fresh=72h", "known/ linked=global/now/", "known/ fresh=often"}}
	r, err = Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Now().Add(30 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Loaded(); !strings.Contains(got, "kv known=0/2 known=1/2;") || !strings.Contains(got, "skipped: known/ fresh=often") {
		t.Errorf("loaded: %s", got)
	}
	if c := r.Content(); !strings.Contains(c, "=== REFUSED KV known/ fresh=often (fresh=often:") || !strings.Contains(r.Outline(), "REFUSED known/ fresh=often") {
		t.Errorf("a bad entry is a REFUSED line:\n%s", c)
	}
}

// `examples/ heads` loads every key's head (its set value) and no body: a shelf of long verbatim bodies costs its heads at
// wake, and each key with a body says how to read it. A plain prefix still loads the bodies, byte for byte as before.
func TestAHeadsPrefixLoadsEveryHeadAndNoBodyAndAPlainOneLoadsTheBodies(t *testing.T) {
	if p, f, err := ParsePrefix("examples/ heads"); err != nil || p != "examples/" || !f.Heads || f.On() {
		t.Fatalf("heads: %q %+v %v", p, f, err)
	}
	// heads beside a filter, in any order, and twice (the same as once)
	if p, f, err := ParsePrefix("known/ linked=now/ heads heads"); err != nil || p != "known/" || !f.Heads || strings.Join(f.Linked, "|") != "now/" {
		t.Fatalf("heads with linked: %q %+v %v", p, f, err)
	}
	if _, f, err := ParsePrefix("examples/"); err != nil || f.Heads {
		t.Fatalf("a plain prefix is not heads: %+v %v", f, err)
	}
	for _, bad := range []string{"examples/ heads=1", "examples/ head", "examples/ HEADS"} {
		if _, _, err := ParsePrefix(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	st := listStore(t)
	body := strings.Repeat("BODYTEXT verbatim doc line\n", 40)
	put(t, st, "webshop", map[string]string{"examples/tea/01": "tea actions head", "examples/tea/02": "tea url head", "examples/q/00": "q index head"},
		map[string]string{"examples/tea/01": body, "examples/q/00": body})
	l := List{Prefixes: []string{"examples/ heads"}}
	r, err := Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	// the read itself carries no body, not only the print: the bytes never leave the store
	for _, n := range r.Prefixes[0].Notes {
		if n.Body != "" {
			t.Errorf("%s: a heads read returned its body (%d bytes)", n.Key, len(n.Body))
		}
	}
	c := r.Content()
	for _, w := range []string{"=== KV examples/ (3 notes, heads only:", "examples/q/00: q index head [body 1080 B]\n",
		"examples/tea/01: tea actions head [body 1080 B]\n", "examples/tea/02: tea url head\n"} {
		if !strings.Contains(c, w) {
			t.Errorf("%q missing from\n%s", w, c)
		}
	}
	if strings.Contains(c, "BODYTEXT") {
		t.Errorf("a heads prefix loaded body bytes:\n%s", c)
	}
	if got := r.Loaded(); !strings.Contains(got, "kv examples=3 heads;") {
		t.Errorf("loaded: %s", got)
	}
	if out := r.Outline(); !strings.Contains(out, "examples/ (3 notes, heads only:") {
		t.Errorf("outline:\n%s", out)
	}
	// heads with a filter: the count is the filter's, and still heads
	l = List{Prefixes: []string{"examples/ heads fresh=1h", "examples/"}}
	r, err = Build(context.Background(), st, BuildIn{Project: "webshop", List: l, Home: "/nohome", Pwd: "/w", Now: time.Now().Add(30 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Loaded(); !strings.Contains(got, "kv examples=0/3 heads examples=3;") {
		t.Errorf("loaded: %s", got)
	}
	// the plain prefix: every body, whole, as before
	if c := r.Content(); strings.Count(c, body) != 2 || !strings.Contains(c, "=== KV examples/ (3 notes)\n") || strings.Contains(c, "[body ") {
		t.Errorf("a plain prefix did not load its bodies as before:\n%s", c)
	}
}
