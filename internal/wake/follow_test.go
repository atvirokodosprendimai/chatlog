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

// followGraph: now/a is the one key under now/. Out of it: applies_to known/k, decided_by chat:1 (a pointer, no key),
// see_also known/gone (deleted, with fact/behind past it). Into it: rule/r see_also now/a. Past known/k: lesson/l, which
// affects rule/r again (a cycle) and sees fact/f a hop further.
func followGraph(t *testing.T) *store.Store {
	t.Helper()
	ctx, st := context.Background(), openStore(t)
	if _, err := st.KVWrite(ctx, "p", map[string]string{"now/a": "A", "known/k": "K", "rule/r": "R", "lesson/l": "L", "fact/f": "F",
		"known/gone": "G", "fact/behind": "B", "fact/past": "P"}, nil); err != nil {
		t.Fatal(err)
	}
	// fact/past hangs only on the pointer chat:1: it would be a second hop if a pointer were walked on
	if err := st.KVLink(ctx, "p", []store.Link{{S: "now/a", P: "applies_to", O: "known/k"}, {S: "now/a", P: "decided_by", O: "chat:1"},
		{S: "now/a", P: "see_also", O: "known/gone"}, {S: "known/gone", P: "see_also", O: "fact/behind"}, {S: "rule/r", P: "see_also", O: "now/a"},
		{S: "known/k", P: "see_also", O: "lesson/l"}, {S: "lesson/l", P: "affects", O: "rule/r"}, {S: "lesson/l", P: "see_also", O: "fact/f"},
		{S: "fact/past", P: "decided_by", O: "chat:1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(ctx, "p", nil, []string{"known/gone"}); err != nil {
		t.Fatal(err)
	}
	return st
}

func buildFollow(t *testing.T, st *store.Store, l List, o FollowOverride) Report {
	t.Helper()
	r, err := Build(context.Background(), st, BuildIn{Project: "p", List: l, Now: time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC), Follow: o})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Two hops, both ways: the out edge (known/k), the in edge (rule/r), the pointer as an object (chat:1), the second hop
// (lesson/l); rule/r, met again through the cycle, once; the deleted key and what stands only behind it never; fact/f, a
// third hop, not. Each entry carries the link that reached it as written, so its direction reads off the line.
func TestAFollowLineWalksTwoHopsBothWaysEachKeyOnce(t *testing.T) {
	st := followGraph(t)
	r := buildFollow(t, st, List{Follows: []string{"now/ 2"}}, FollowOverride{})
	want := "=== KV follow now/ (2 hops over kv_link, both ways, from 1 keys: 3 keys, 1 objects, heads only)\n" +
		"known/k: K\n  hop 1: now/a applies_to known/k\n" +
		"object chat:1\n  hop 1: now/a decided_by chat:1\n" +
		"rule/r: R\n  hop 1: rule/r see_also now/a\n" +
		"lesson/l: L\n  hop 2: known/k see_also lesson/l\n"
	if got := r.Content(); got != want {
		t.Fatalf("the section:\n%s\nwant\n%s", got, want)
	}
	if l := r.Loaded(); l != "LOADED files=0/0 lines=0 kv follow=3; skipped: none" {
		t.Fatalf("LOADED counts the keys, not the object: %s", l)
	}
	if o := r.Outline(); !strings.Contains(o, `  follow now/ 2 hops (3 keys, 1 objects reached over kv_link, both ways): kv_read prefixes ["now/"] follow 3`+"\n") {
		t.Fatalf("the outline names the walk and the call:\n%s", o)
	}
}

// The depth is the line's, in hops: 1 is the start keys' own edges, 3 reaches fact/f; the flag replaces it for the run,
// and 0 (from the line or the flag) walks nothing and leaves no section and no follow= count.
func TestTheDepthIsTheLinesUnlessTheFlagSaysAndZeroIsOff(t *testing.T) {
	st := followGraph(t)
	keys := func(r Report) string {
		var k []string
		for _, f := range r.Follows {
			for _, x := range f.Reached {
				k = append(k, x.Key)
			}
		}
		return strings.Join(k, " ")
	}
	for _, c := range []struct {
		line string
		o    FollowOverride
		want string
	}{
		{"now/ 1", FollowOverride{}, "known/k chat:1 rule/r"},
		{"now/ 2", FollowOverride{}, "known/k chat:1 rule/r lesson/l"},
		{"now/ 3", FollowOverride{}, "known/k chat:1 rule/r lesson/l fact/f"},
		{"now/ 2", FollowOverride{Set: true, Hops: 1}, "known/k chat:1 rule/r"},
		{"now/ 1", FollowOverride{Set: true, Hops: 3}, "known/k chat:1 rule/r lesson/l fact/f"},
	} {
		if got := keys(buildFollow(t, st, List{Follows: []string{c.line}}, c.o)); got != c.want {
			t.Errorf("%s %+v: %q, want %q", c.line, c.o, got, c.want)
		}
	}
	plain := buildFollow(t, st, List{Prefixes: []string{"now/"}}, FollowOverride{})
	for _, c := range []struct {
		line string
		o    FollowOverride
	}{{"now/ 0", FollowOverride{}}, {"now/ 2", FollowOverride{Set: true, Hops: 0}}} {
		r := buildFollow(t, st, List{Prefixes: []string{"now/"}, Follows: []string{c.line}}, c.o)
		if len(r.Follows) != 0 || r.Content() != plain.Content() || r.Loaded() != plain.Loaded() {
			t.Errorf("%s %+v: off is the list without the line: %q", c.line, c.o, r.Loaded())
		}
	}
	if l := plain.Loaded(); l != "LOADED files=0/0 lines=0 kv now=1; skipped: none" || strings.Contains(plain.Content(), followHeader) {
		t.Fatalf("no follow line: the dump and LOADED as before: %s", l)
	}
}

// A list file's follow line is checked when it is loaded; one written into the notes by hand that does not parse is a
// REFUSED line of the wake, named among the skipped, and the rest loads. The list keeps its follow lines through the notes.
func TestAFollowLineIsCheckedAtLoadAndARefusedOneIsSkipped(t *testing.T) {
	l, _, err := ParseListFile(strings.NewReader("prefix now/\nfollow   waits/   2\n"), system.Roles{})
	if err != nil || strings.Join(l.Follows, "|") != "waits/ 2" || l.Keys()[ListPrefix+"follow/01"] != "waits/ 2" {
		t.Fatalf("parsed and keyed: %v %+v", err, l)
	}
	for _, bad := range []string{"follow now/", "follow now/ x", "follow now/ -1", "follow now/ 10", "follow now/ 2 3"} {
		if _, _, err := ParseListFile(strings.NewReader(bad+"\n"), system.Roles{}); err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("%q: refused with its line: %v", bad, err)
		}
	}
	ctx, st := context.Background(), followGraph(t)
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{ListPrefix + "follow/01": "now/ 1", ListPrefix + "follow/02": "now/ x"}, nil); err != nil {
		t.Fatal(err)
	}
	layers, err := ReadList(ctx, ReadListIn{Store: st})
	got := layers.Global
	if err != nil || strings.Join(got.Follows, "|") != "now/ 1|now/ x" || got.Empty() {
		t.Fatalf("read back: %v %+v", err, got)
	}
	r := buildFollow(t, st, got, FollowOverride{})
	if l := r.Loaded(); l != "LOADED files=0/0 lines=0 kv follow=2; skipped: follow now/ x" || !strings.Contains(r.Content(), "=== REFUSED KV follow now/ x (") {
		t.Fatalf("the good line loads, the bad one is skipped: %s\n%s", l, r.Content())
	}
}

// A walk the cap stopped ends its section with a CUT line naming the kv_read that walks the same.
func TestACutFollowSaysSoAndNamesTheCall(t *testing.T) {
	f := Follow{Prefix: "now/", Hops: 2, Starts: 1, Truncated: true, Reached: []store.Reached{{Key: "known/k", Head: "K", Depth: 2, Via: store.Via{S: "now/a", P: "see_also", O: "known/k"}}}}
	if got := f.content(); !strings.HasSuffix(got, "known/k: K\n  hop 1: now/a see_also known/k\n=== KV follow now/ CUT at 500: more stood beyond the last one: kv_read prefixes [\"now/\"] follow 3\n") {
		t.Fatalf("%s", got)
	}
}
