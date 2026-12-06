// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestFindReadsKeysChatIDsAndCommitsInsideValues(t *testing.T) {
	got := Find(FindIn{
		Notes: []store.KV{
			{Key: "rule/a", Value: "RULE x -> fact/b, see chat:12 and chatlog@0074db3f; also (rule/a) and lib/none."},
			{Key: "fact/b", Value: "SUPERSEDED by rule/a, fact/b."},
			{Key: "tool/c", Value: "built at webshop@0074db3 and tools@abcdef1, chat:7 chat:7"},
		},
		Aliases: []string{"chatlog", "webshop"},
	})
	want := []Found{
		{store.Link{S: "rule/a", P: "decided_by", O: "chat:12"}, RuleChat},
		{store.Link{S: "rule/a", P: "see_also", O: "chatlog@0074db3f"}, RuleCommit},
		{store.Link{S: "rule/a", P: "supersedes", O: "fact/b"}, RuleNamed}, // the pair's see_also gives way to it
		{store.Link{S: "tool/c", P: "decided_by", O: "chat:7"}, RuleChat},
		{store.Link{S: "tool/c", P: "see_also", O: "webshop@0074db3"}, RuleCommit},
	}
	if !slices.Equal(got.Links, want) {
		t.Fatalf("links:\n%v\nwant\n%v", got.Links, want)
	}
	if got.Keys != 3 || got.Supersedes != 1 || got.DecidedBy != 2 || got.SeeAlso != 2 {
		t.Fatalf("counts: %+v", got)
	}
	if none := Find(FindIn{Notes: []store.KV{{Key: "rule/a", Value: "webshop@0074db3"}}}); len(none.Links) != 0 {
		t.Fatalf("with no alias known, alias@sha names nothing: %v", none.Links)
	}
}

// One case per rule of docs/kv-autolink.md, and one per never: each gives exactly these edges.
func TestFindRules(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }
	l := func(s, p, o, rule string) Found { return Found{store.Link{S: s, P: p, O: o}, rule} }
	for _, c := range []struct {
		name    string
		notes   []store.KV
		linked  []Pair
		want    []Found
		already int
	}{
		{"replaces X: the note supersedes X", []store.KV{{Key: "rule/b2", Value: "M said; replaces rule/b1"}, {Key: "rule/b1", Value: "old"}},
			nil, []Found{l("rule/b2", "supersedes", "rule/b1", RuleWording)}, 0},
		{"superseded by X: X supersedes the note", []store.KV{{Key: "rule/c1", Value: "old way, superseded by rule/c2"}, {Key: "rule/c2", Value: "new"}},
			nil, []Found{l("rule/c2", "supersedes", "rule/c1", RuleWording)}, 0},
		{"kartojasi: the named repeats link each other", []store.KV{{Key: "lesson/k", Value: "kartojasi 3 (lesson/a, lesson/b)"},
			{Key: "lesson/a", Value: "x"}, {Key: "lesson/b", Value: "y"}},
			nil, []Found{l("lesson/k", "see_also", "lesson/a", RuleNamed), l("lesson/k", "see_also", "lesson/b", RuleNamed),
				l("lesson/a", "see_also", "lesson/b", RuleRepeats)}, 0},
		{"chat: is where it was decided", []store.KV{{Key: "rule/d", Value: "M 12-06 'x' chat:61489"}},
			nil, []Found{l("rule/d", "decided_by", "chat:61489", RuleChat)}, 0},
		{"family: older members to the newest by write time", []store.KV{{Key: "lesson/cut-1203", Value: "c", Time: at(2)},
			{Key: "lesson/cut-1202", Value: "b", Time: at(1)}, {Key: "lesson/cut", Value: "a", Time: at(0)},
			{Key: "now/x-1201", Value: "s", Time: at(0)}, {Key: "now/x-1202", Value: "s", Time: at(1)}},
			nil, []Found{l("lesson/cut", "see_also", "lesson/cut-1203", RuleFamily), l("lesson/cut-1202", "see_also", "lesson/cut-1203", RuleFamily)}, 0},
		{"never an edge to now/", []store.KV{{Key: "rule/e", Value: "see now/state-1200 and rule/f"}, {Key: "now/state-1200", Value: "s"}, {Key: "rule/f", Value: "f"}},
			nil, []Found{l("rule/e", "see_also", "rule/f", RuleNamed)}, 0},
		{"global/X names the global key X", []store.KV{{Key: "rule/g", Value: "see global/rule/h"}, {Key: "rule/h", Value: "h"}},
			nil, []Found{l("rule/g", "see_also", "rule/h", RuleNamed)}, 0},
		{"a pair already linked either way gets nothing", []store.KV{{Key: "rule/i", Value: "see rule/j"}, {Key: "rule/j", Value: "j"}},
			[]Pair{PairOf("rule/j", "rule/i")}, nil, 1},
		{"the strongest edge of a pair wins across notes", []store.KV{{Key: "rule/m", Value: "see rule/n"}, {Key: "rule/n", Value: "SUPERSEDED by rule/m"}},
			nil, []Found{l("rule/m", "supersedes", "rule/n", RuleNamed)}, 0},
		{"a key not among the notes is no target", []store.KV{{Key: "rule/o", Value: "see rule/nowhere and itself rule/o"}}, nil, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			linked := map[Pair]bool{}
			for _, p := range c.linked {
				linked[p] = true
			}
			got := Find(FindIn{Notes: c.notes, Linked: linked})
			if !slices.Equal(got.Links, c.want) || got.Already != c.already {
				t.Fatalf("got %v (already %d)\nwant %v (already %d)", got.Links, got.Already, c.want, c.already)
			}
		})
	}
}

func TestAutolinkWritesTheEdgesInOneCallAndASecondRunFindsNothing(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE see fact/b", "fact/b": "SUPERSEDED see chat:5 and rule/a"}, nil); err != nil {
		t.Fatal(err)
	}
	var dry bytes.Buffer
	if out, err := Autolink(ctx, AutolinkIn{Store: s, Project: "p", Dry: true, Out: &dry}); err != nil || out.Failed != 0 {
		t.Fatalf("dry: %+v %v", out, err)
	}
	head := "keys 2, edges found 2 (supersedes 1, decided_by 1, see_also 0), already linked 0\n" +
		"rule named: 1\nrule wording: 0\nrule kartojasi: 0\nrule chat: 1\nrule commit: 0\nrule family: 0\n"
	if want := head + "rule/a\tsupersedes\tfact/b\tnamed\nfact/b\tdecided_by\tchat:5\tchat\n"; dry.String() != want {
		t.Fatalf("dry:\n%q\nwant\n%q", dry.String(), want)
	}
	if o, _, _ := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{}); len(o["rule/a"]) != 0 {
		t.Fatalf("a dry run wrote edges: %v", o)
	}
	c := &countingNotes{Store: s, calls: map[string]int{}}
	var buf, undo bytes.Buffer
	out, err := Autolink(ctx, AutolinkIn{Store: c, Project: "p", Out: &buf, Undo: &undo})
	if err != nil || out.Failed != 0 || out.Found.Keys != 2 || c.calls["KVLink"] != 1 || !strings.HasSuffix(buf.String(), "batch 1: ok\n") {
		t.Fatalf("one call, one transaction: %+v %v %v\n%s", out, err, c.calls, buf.String())
	}
	o, _, err := s.KVEdges(ctx, "p", []string{"rule/a", "fact/b"}, time.Time{})
	if err != nil || !slices.Equal(o["rule/a"], []store.Edge{{P: "supersedes", O: "fact/b"}}) || !slices.Equal(o["fact/b"], []store.Edge{{P: "decided_by", O: "chat:5"}}) {
		t.Fatalf("the edges did not land: %v %v", o, err)
	}
	if want := "{\"s\":\"rule/a\",\"p\":\"supersedes\",\"o\":\"fact/b\",\"rule\":\"named\"}\n{\"s\":\"fact/b\",\"p\":\"decided_by\",\"o\":\"chat:5\",\"rule\":\"chat\"}\n"; undo.String() != want {
		t.Fatalf("undo file:\n%s\nwant\n%s", undo.String(), want)
	}
	again, err := Autolink(ctx, AutolinkIn{Store: s, Project: "p", Out: &bytes.Buffer{}})
	if err != nil || len(again.Found.Links) != 0 || again.Found.Already != 3 {
		t.Fatalf("a second run: %+v %v", again.Found, err)
	}
}

// Undo takes back exactly what one run wrote: an edge written by hand stays.
func TestUndoDeletesOnlyTheRunsEdges(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "see fact/b", "fact/b": "b"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "applies_to", O: "chat:1"}}, nil); err != nil {
		t.Fatal(err)
	}
	var undo bytes.Buffer
	if _, err := Autolink(ctx, AutolinkIn{Store: s, Project: "p", Out: &bytes.Buffer{}, Undo: &undo}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if u, err := Undo(ctx, UndoIn{Store: s, Project: "p", From: strings.NewReader(undo.String() + "\n"), Out: &out}); err != nil || u.Edges != 1 || out.String() != "deleted 1 edges\n" {
		t.Fatalf("%+v %v %q", u, err, out.String())
	}
	o, _, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
	if err != nil || !slices.Equal(o["rule/a"], []store.Edge{{P: "applies_to", O: "chat:1"}}) {
		t.Fatalf("after undo: %v %v", o, err)
	}
	if _, err := Undo(ctx, UndoIn{Store: s, Project: "p", From: strings.NewReader("{\"s\":\"rule/a\"}\n"), Out: &out}); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("a line that is no edge: %v", err)
	}
}

func TestDangleProposesRepointOrDelete(t *testing.T) {
	live := map[string]int64{"rule/a": 1, "rule/x-1201": 2, "rule/x-1205": 3, "rule/h": 4, "now/n": 5}
	e := func(s, p, o string) store.Link { return store.Link{S: s, P: p, O: o} }
	got := Dangle(DangleIn{Live: live, Edges: []store.Link{
		e("rule/a", "see_also", "rule/x-1130"),
		e("rule/a", "see_also", "global/rule/h"),
		e("rule/a", "see_also", "rule/gone"),
		e("rule/gone2", "affects", "rule/a"),
		e("rule/a", "see_also", "chat:9"),
		e("rule/a", "see_also", "now/n-1"),
		e("rule/a", "see_also", "rule/x-1130"),
		e("rule/x-1205", "see_also", "rule/x-1100"),
	}})
	want := []DanglingFix{
		{e("rule/a", "see_also", "rule/x-1130"), FixRepoint, e("rule/a", "see_also", "rule/x-1205")},
		{e("rule/a", "see_also", "global/rule/h"), FixRepoint, e("rule/a", "see_also", "rule/h")},
		{e("rule/a", "see_also", "rule/gone"), FixDelete, store.Link{}},
		{e("rule/gone2", "affects", "rule/a"), FixDelete, store.Link{}},
		{e("rule/a", "see_also", "now/n-1"), FixDelete, store.Link{}},
		{e("rule/x-1205", "see_also", "rule/x-1100"), FixDelete, store.Link{}}, // the newest of its family is itself
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got\n%v\nwant\n%v", got, want)
	}
}

func TestDanglingPrintsAndAppliesOnlyWhenAsked(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "a", "rule/x-1205": "x", "rule/old": "o"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "see_also", O: "rule/x-1130"}, {S: "rule/a", P: "see_also", O: "rule/zz"},
		{S: "rule/old", P: "affects", O: "rule/a"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", nil, []string{"rule/old"}); err != nil {
		t.Fatal(err)
	}
	var dry bytes.Buffer
	d, err := Dangling(ctx, DanglingIn{Store: s, Project: "p", Out: &dry})
	if err != nil || d.Repoint != 1 || d.Deleted != 2 || !strings.HasPrefix(dry.String(), "dangling 3: repoint 1, delete 2\n") {
		t.Fatalf("%+v %v\n%s", d, err, dry.String())
	}
	if o, _, _ := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{}); len(o["rule/a"]) != 2 {
		t.Fatalf("a look without apply changed the edges: %v", o)
	}
	if _, err := Dangling(ctx, DanglingIn{Store: s, Project: "p", Apply: true, Out: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	o, in, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
	if err != nil || !slices.Equal(o["rule/a"], []store.Edge{{P: "see_also", O: "rule/x-1205"}}) || len(in["rule/a"]) != 0 {
		t.Fatalf("after apply: out %v in %v %v", o, in, err)
	}
}
