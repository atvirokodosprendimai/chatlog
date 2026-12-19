// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// ReadRecent reads the project's and the global notes, the deleted ones too, each with its edges either way; 0 minutes
// reads nothing. The window's end is the time a key was read back at, so the test needs no clock of its own.
func TestReadRecentHasTheProjectsTheGlobalAndTheDeletedKeysWithTheirEdges(t *testing.T) {
	ctx := own("p")
	st := openStore(t)
	if _, err := st.KVWritePlan(ctx, store.KVPlan{Project: "p", Set: map[string]string{"now/a": "the handoff", "task/gone": "was open", "known/k": "a gotcha"}, Body: map[string]string{"now/a": "the long text"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"global/rule/g": "a global rule"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVLink(ctx, "p", []store.Link{{S: "now/a", P: "applies_to", O: "repo/x"}, {S: "known/k", P: "see_also", O: "now/a"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(ctx, "p", nil, []string{"task/gone"}); err != nil {
		t.Fatal(err)
	}
	all, err := st.KVReadFull(ctx, "p", nil, []string{""}, time.Time{}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	var last time.Time
	for _, k := range all {
		if c := k.Changed(); c.After(last) {
			last = c
		}
	}
	r := ReadRecent(ctx, RecentIn{Store: st, Project: "p", Minutes: 20, Now: last.Add(time.Minute)})
	keys := map[string]store.KV{}
	for _, k := range r.Notes {
		keys[k.Key] = k
	}
	a, gone, g := keys["now/a"], keys["task/gone"], keys["global/rule/g"]
	if !r.On || r.Err != "" || len(r.Notes) != 4 || a.Body != "the long text" || gone.DeletedAt == nil || gone.Value != "was open" || g.Value != "a global rule" {
		t.Fatalf("project, global and deleted keys, bodies whole: %+v", r)
	}
	if len(a.Out) != 1 || a.Out[0].P != "applies_to" || a.Out[0].O != "repo/x" || len(a.In) != 1 || a.In[0].S != "known/k" || a.In[0].P != "see_also" {
		t.Fatalf("edges out and in: %+v %+v", a.Out, a.In)
	}
	if r := ReadRecent(ctx, RecentIn{Store: st, Project: "p", Minutes: 20, Now: last.Add(21 * time.Minute)}); !r.On || len(r.Notes) != 0 {
		t.Fatalf("written before the window: not in it: %+v", r.Notes)
	}
	if r := ReadRecent(ctx, RecentIn{Store: st, Project: "p", Minutes: 0, Now: last}); r.On || len(r.Notes) != 0 {
		t.Fatalf("0 minutes: no section: %+v", r)
	}
}

// The section sits after the list: each key in the line form of a KV section, a deleted one marked, its edges under it,
// a key the list already printed whole named only. The LOADED line counts it; with it off the dump is as before.
func TestTheRecentSectionFollowsTheListAndIsCounted(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	del := now.Add(-2 * time.Minute)
	rep := Report{Prefixes: []Prefix{{Prefix: "rule/", Notes: []store.KV{{Key: "rule/r", Value: "the rule's own words", Project: "p"}}, Total: 1}}}
	rec := Recent{On: true, Minutes: 20, Since: now.Add(-20 * time.Minute), Until: now, Notes: []store.KV{
		{Key: "now/a", Value: "the handoff", Body: "the long text", Project: "p", Time: now.Add(-time.Minute), Out: []store.Edge{{P: "applies_to", O: "repo/x"}}, In: []store.Edge{{S: "task/d", P: "see_also"}}},
		{Key: "task/d", Value: "was open", Project: "p", Time: now.Add(-time.Hour), DeletedAt: &del},
		{Key: "rule/r", Value: "the rule's own words", Project: "p", Time: now.Add(-3 * time.Minute)},
	}}
	in := DumpIn{Report: rep, Recent: rec}
	c := Compose(in)
	want := "=== KV recent (edited in the 20 min before 2026-12-03T12:00:00Z: 3 keys, newest change first)\n" +
		"now/a: the handoff\nthe long text\n  out: applies_to repo/x\n  in: task/d see_also\n" +
		"task/d: was open\n  deleted_at: 2026-12-03T11:58:00Z\n" +
		"rule/r (whole above)\n"
	if !strings.HasPrefix(c.Text, rep.Content()) || c.Text[len(rep.Content()):] != want {
		t.Fatalf("the section after the list:\n%s\nwant\n%s", c.Text[len(rep.Content()):], want)
	}
	if strings.Count(c.Text, "the rule's own words") != 1 || len(c.Parts) != 1 || !strings.HasPrefix(c.Text[c.Parts[0].At:], c.Parts[0].Header) {
		t.Fatalf("one copy of a whole key; the part where it says: %v", c.Parts)
	}
	if l := in.Loaded(); !strings.Contains(l, " recent=3; skipped: ") {
		t.Fatalf("LOADED counts it: %s", l)
	}
	if off := (DumpIn{Report: rep}); DumpText(off) != rep.Content() || off.Loaded() != rep.Loaded() {
		t.Fatal("off: the dump and the LOADED line as before")
	}
}

// Under max_bytes the section keeps its newest keys whole and says how many it left out and the call that gets them.
func TestTheCapCutsTheOldestRecentKeysAndNamesTheCall(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	rec := Recent{On: true, Minutes: 20, Since: now.Add(-20 * time.Minute), Until: now}
	for i := range 50 { // 1 kB each, newest first
		rec.Notes = append(rec.Notes, store.KV{Key: fmt.Sprintf("now/k%02d", i), Value: strings.Repeat("v", 1000), Project: "p", Time: now.Add(-time.Duration(i) * time.Second)})
	}
	in := DumpIn{Report: Report{Steps: []string{"s"}}, Recent: rec, MaxBytes: 20000}
	c := Compose(in)
	if len(c.Text) > in.MaxBytes || !strings.Contains(c.Text, "now/k00: ") || strings.Contains(c.Text, "now/k49: ") {
		t.Fatalf("%d bytes over %d, or not the newest kept", len(c.Text), in.MaxBytes)
	}
	shown := strings.Count(c.Text, "\nnow/k")
	left := fmt.Sprintf("%d of 50 keys left out (the oldest): kv_read prefixes [\"\", \"global/\"] changed_since=2026-12-03T11:40:00Z with_deleted 1 follow 1 full 1", 50-shown)
	if shown == 0 || !strings.Contains(c.Text, left) || !strings.Contains(c.Cut, left) || !strings.Contains(in.Loaded(), fmt.Sprintf(" recent=%d;", shown)) {
		t.Fatalf("says what it left out: %q\n%s", c.Cut, c.Text[len(c.Text)-400:])
	}
}

// With Keys the part holds the newest Keys keys even when the window is empty; Since is the oldest kept change, so the
// cut line's kv_read reaches every kept key; Keys 0 is the window alone; the header names both rules.
func TestReadRecentKeepsTheNewestKeysPastTheWindow(t *testing.T) {
	ctx := own("p")
	st := openStore(t)
	for _, k := range []string{"now/a", "now/b", "now/c", "now/d"} {
		if _, err := st.KVWrite(ctx, "p", map[string]string{k: "v"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"global/rule/g": "a global rule"}, nil); err != nil {
		t.Fatal(err)
	}
	all, err := st.KVReadFull(ctx, "p", nil, recentPrefixes, time.Time{}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	newest := domain.Newest(headsOf(all))
	if len(newest) != 5 {
		t.Fatalf("five keys seen: %+v", newest)
	}
	now := newest[0].Changed.Add(time.Hour) // the 20 min window holds nothing
	r := ReadRecent(ctx, RecentIn{Store: st, Project: "p", Minutes: 20, Keys: 3, Now: now})
	var got, want []string
	for _, n := range r.Notes {
		got = append(got, n.Key)
	}
	for _, h := range newest[:3] {
		want = append(want, h.Key)
	}
	if r.Err != "" || strings.Join(got, " ") != strings.Join(want, " ") || r.Rule != domain.RuleCount || !r.Since.Equal(newest[2].Changed) || r.Keys != 3 {
		t.Fatalf("the 3 newest keys, since the oldest kept: %v want %v, rule %s since %s (%s)", got, want, r.Rule, r.Since, newest[2].Changed)
	}
	if got[0] != "global/rule/g" {
		t.Fatalf("the global key, written last, is the newest and named with global/: %v", got)
	}
	if !strings.Contains(r.recentCall(), "changed_since="+newest[2].Changed.UTC().Format(time.RFC3339)) {
		t.Fatalf("the call reaches the oldest kept key: %s", r.recentCall())
	}
	head := fmt.Sprintf("=== KV recent (the 3 newest keys, or every key edited in the 20 min before %s when more: 3 keys, newest change first)\n", now.UTC().Format(time.RFC3339))
	if c := Compose(DumpIn{Report: Report{Steps: []string{"s"}}, Recent: r}); !strings.Contains(c.Text, head) {
		t.Fatalf("the header names both rules:\n%s", c.Text)
	}
	if w := ReadRecent(ctx, RecentIn{Store: st, Project: "p", Minutes: 20, Now: now}); !w.On || len(w.Notes) != 0 || w.Rule != domain.RuleWindow {
		t.Fatalf("Keys 0: the window alone, empty: %+v", w)
	}
}
