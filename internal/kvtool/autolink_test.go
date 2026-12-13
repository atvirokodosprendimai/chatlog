// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"context"
	"fmt"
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

// testCtx is the context of every test here: its caller's own project is "p", the made-up project the tests write
// under, as a door marks a request with its caller's own default (store.WithOwn).
var testCtx = store.WithOwn(context.Background(), "p")

func TestFindReadsKeysChatIDsAndCommitsInsideValues(t *testing.T) {
	got := Find(FindIn{
		Notes: []store.KV{
			{Key: "rule/a", Value: "RULE x -> fact/b, see chat:12 and chatlog@abc1234f; also (rule/a) and lib/none."},
			{Key: "fact/b", Value: "SUPERSEDED by rule/a, fact/b."},
			{Key: "tool/c", Value: "built at webshop@abc1234 and tools@abcdef1, chat:7 chat:7"},
		},
		Aliases: []string{"chatlog", "webshop"},
	})
	want := []Found{
		{store.Link{S: "rule/a", P: "decided_by", O: "chat:12"}, RuleChat},
		{store.Link{S: "rule/a", P: "see_also", O: "chatlog@abc1234f"}, RuleCommit},
		{store.Link{S: "rule/a", P: "supersedes", O: "fact/b"}, RuleNamed}, // the pair's see_also gives way to it
		{store.Link{S: "tool/c", P: "decided_by", O: "chat:7"}, RuleChat},
		{store.Link{S: "tool/c", P: "see_also", O: "webshop@abc1234"}, RuleCommit},
	}
	if !slices.Equal(got.Links, want) {
		t.Fatalf("links:\n%v\nwant\n%v", got.Links, want)
	}
	if got.Keys != 3 || got.Supersedes != 1 || got.DecidedBy != 2 || got.SeeAlso != 2 {
		t.Fatalf("counts: %+v", got)
	}
	if none := Find(FindIn{Notes: []store.KV{{Key: "rule/a", Value: "webshop@abc1234"}}}); len(none.Links) != 0 {
		t.Fatalf("with no alias known, alias@sha names nothing: %v", none.Links)
	}
}

// One case per rule of docs/kv-linkgen.md, and one per never: each gives exactly these edges.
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
		{"replaces X: the note supersedes X", []store.KV{{Key: "rule/b2", Value: "a person said; replaces rule/b1"}, {Key: "rule/b1", Value: "old"}},
			nil, []Found{l("rule/b2", "supersedes", "rule/b1", RuleWording)}, 0},
		{"superseded by X: X supersedes the note", []store.KV{{Key: "rule/c1", Value: "old way, superseded by rule/c2"}, {Key: "rule/c2", Value: "new"}},
			nil, []Found{l("rule/c2", "supersedes", "rule/c1", RuleWording)}, 0},
		{"the repeat word: the named repeats link each other", []store.KV{{Key: "lesson/k", Value: "again 3 (lesson/a, lesson/b)"},
			{Key: "lesson/a", Value: "x"}, {Key: "lesson/b", Value: "y"}},
			nil, []Found{l("lesson/k", "see_also", "lesson/a", RuleNamed), l("lesson/k", "see_also", "lesson/b", RuleNamed),
				l("lesson/a", "see_also", "lesson/b", RuleRepeats)}, 0},
		{"chat: is where it was decided", []store.KV{{Key: "rule/d", Value: "a person 01-01 'x' chat:1"}},
			nil, []Found{l("rule/d", "decided_by", "chat:1", RuleChat)}, 0},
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
		{"a self edge is never written", []store.KV{{Key: "rule/s", Value: "replaces rule/s"}}, nil, nil, 0},
		{"a negated wording links but supersedes nothing", []store.KV{{Key: "rule/p1", Value: "no longer supersedes rule/p2"}, {Key: "rule/p2", Value: "x"},
			{Key: "rule/p3", Value: "x; not superseded by rule/p4"}, {Key: "rule/p4", Value: "y"}},
			nil, []Found{l("rule/p1", "see_also", "rule/p2", RuleNamed), l("rule/p3", "see_also", "rule/p4", RuleNamed)}, 0},
		{"waits/ and todo/ are no families", []store.KV{{Key: "waits/x-1201", Value: "a", Time: at(0)}, {Key: "waits/x-1202", Value: "b", Time: at(1)},
			{Key: "todo/y-1201", Value: "a", Time: at(0)}, {Key: "todo/y-1202", Value: "b", Time: at(1)}}, nil, nil, 0},
		{"a letter suffix and a date suffix join the family", []store.KV{{Key: "lesson/q-2026-11-21", Value: "c", Time: at(2)},
			{Key: "lesson/q-1130b", Value: "b", Time: at(1)}, {Key: "lesson/q", Value: "a", Time: at(0)}},
			nil, []Found{l("lesson/q", "see_also", "lesson/q-2026-11-21", RuleFamily), l("lesson/q-1130b", "see_also", "lesson/q-2026-11-21", RuleFamily)}, 0},
		{"chat: to an already linked pair gets nothing", []store.KV{{Key: "rule/d", Value: "chat:7"}}, []Pair{PairOf("rule/d", "chat:7")}, nil, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			linked := map[Pair]bool{}
			for _, p := range c.linked {
				linked[p] = true
			}
			got := Find(FindIn{Notes: c.notes, Linked: linked, Roles: setupRoles(t)})
			if !slices.Equal(got.Links, c.want) || got.Already != c.already {
				t.Fatalf("got %v (already %d)\nwant %v (already %d)", got.Links, got.Already, c.want, c.already)
			}
		})
	}

	// a stem of more than familyMax keys is a word, not a family
	var many []store.KV
	for i := range familyMax + 1 {
		many = append(many, store.KV{Key: fmt.Sprintf("known/w-12%02d", i+1), Value: "w", Time: at(i)})
	}
	if got := Find(FindIn{Notes: many, Roles: setupRoles(t)}); len(got.Links) != 0 {
		t.Fatalf("%d members made a family: %v", len(many), got.Links)
	}
	// the repeat word takes the first repeatsMax keys in the order the value names them
	notes := []store.KV{{Key: "lesson/k7", Value: "again 7: lesson/z lesson/y lesson/x lesson/w lesson/v lesson/u lesson/t"}}
	for _, k := range []string{"t", "u", "v", "w", "x", "y", "z"} {
		notes = append(notes, store.KV{Key: "lesson/" + k, Value: k})
	}
	got := Find(FindIn{Notes: notes, Roles: setupRoles(t)})
	if got.ByRule[RuleRepeats] != 15 || got.ByRule[RuleNamed] != 7 || !slices.Contains(got.Links, l("lesson/z", "see_also", "lesson/y", RuleRepeats)) ||
		slices.ContainsFunc(got.Links, func(f Found) bool { return f.Rule == RuleRepeats && (f.S == "lesson/t" || f.O == "lesson/t") }) {
		t.Fatalf("repeat class: %v", got.Links)
	}
}

func TestAutolinkWritesTheEdgesInOneCallAndASecondRunFindsNothing(t *testing.T) {
	ctx, s := testCtx, openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE see fact/b", "fact/b": "SUPERSEDED see chat:5 and rule/a"}, nil); err != nil {
		t.Fatal(err)
	}
	var dry bytes.Buffer
	if out, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: s, Project: "p", Dry: true, Out: &dry}); err != nil || out.Failed != 0 {
		t.Fatalf("dry: %+v %v", out, err)
	}
	head := "keys 2, edges found 2 (supersedes 1, decided_by 1, see_also 0), already linked 0\n" +
		"rule named: 1\nrule wording: 0\nrule repeat: 0\nrule chat: 1\nrule commit: 0\nrule family: 0\nrule file: 0\nrule url: 0\n"
	if want := head + "rule/a\tsupersedes\tfact/b\tnamed\nfact/b\tdecided_by\tchat:5\tchat\n"; dry.String() != want {
		t.Fatalf("dry:\n%q\nwant\n%q", dry.String(), want)
	}
	if o, _, _ := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{}); len(o["rule/a"]) != 0 {
		t.Fatalf("a dry run wrote edges: %v", o)
	}
	c := &countingNotes{Store: s, calls: map[string]int{}}
	var buf, undo bytes.Buffer
	out, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: c, Project: "p", Out: &buf, Undo: &undo})
	if err != nil || out.Failed != 0 || out.Found.Keys != 2 || c.calls["KVLink"] != 1 || !strings.HasSuffix(buf.String(), "write: ok, 2 edges\n") {
		t.Fatalf("one call, one transaction: %+v %v %v\n%s", out, err, c.calls, buf.String())
	}
	o, _, err := s.KVEdges(ctx, "p", []string{"rule/a", "fact/b"}, time.Time{})
	if err != nil || !slices.Equal(o["rule/a"], []store.Edge{{P: "supersedes", O: "fact/b", By: "src"}}) || !slices.Equal(o["fact/b"], []store.Edge{{P: "decided_by", O: "chat:5", By: "src"}}) {
		t.Fatalf("the edges did not land: %v %v", o, err)
	}
	if want := "{\"s\":\"rule/a\",\"p\":\"supersedes\",\"o\":\"fact/b\",\"rule\":\"named\"}\n{\"s\":\"fact/b\",\"p\":\"decided_by\",\"o\":\"chat:5\",\"rule\":\"chat\"}\n"; undo.String() != want {
		t.Fatalf("undo file:\n%s\nwant\n%s", undo.String(), want)
	}
	again, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: s, Project: "p", Out: &bytes.Buffer{}})
	if err != nil || len(again.Found.Links) != 0 || again.Found.Already != 2 { // pairs, not candidates: rule/a-fact/b was found twice
		t.Fatalf("a second run: %+v %v", again.Found, err)
	}
}

// Undo takes back exactly what one run wrote: an edge written by hand stays.
func TestUndoDeletesOnlyTheRunsEdges(t *testing.T) {
	ctx, s := testCtx, openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "see fact/b", "fact/b": "b"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "applies_to", O: "chat:1"}}, nil); err != nil {
		t.Fatal(err)
	}
	var undo bytes.Buffer
	if _, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: s, Project: "p", Out: &bytes.Buffer{}, Undo: &undo}); err != nil {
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
	for _, bad := range []string{`{"p":"see_also","o":"x"}`, `{"s":"rule/a","o":"x"}`, `{"s":"rule/a","p":"see_also"}`, `not json`} {
		if _, err := Undo(ctx, UndoIn{Store: s, Project: "p", From: strings.NewReader("\n" + bad + "\n"), Out: &out}); err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Fatalf("%s is no edge: %v", bad, err)
		}
	}
	out.Reset()
	if u, err := Undo(ctx, UndoIn{Store: s, Project: "p", From: strings.NewReader(undo.String()), Dry: true, Out: &out}); err != nil || u.Edges != 1 || out.String() != "would delete 1 edges\n" {
		t.Fatalf("dry: %+v %v %q", u, err, out.String())
	}
	out.Reset()
	if u, err := Undo(ctx, UndoIn{Store: s, Project: "p", From: strings.NewReader("\n"), Out: &out}); err != nil || u.Edges != 0 || out.String() != "nothing to undo\n" {
		t.Fatalf("empty: %+v %v %q", u, err, out.String())
	}
}

func TestDangleProposesRepointOrDelete(t *testing.T) {
	live := map[string]int64{"rule/a": 1, "rule/x-1201": 2, "rule/x-1205": 3, "rule/h": 4, "now/n": 5}
	e := func(s, p, o string) store.Link { return store.Link{S: s, P: p, O: o} }
	got := Dangle(DangleIn{Roles: setupRoles(t), Live: live, Edges: []store.Link{
		e("rule/a", "see_also", "rule/x-1130"),
		e("rule/a", "see_also", "global/rule/h"),
		e("rule/a", "see_also", "rule/gone"),
		e("rule/gone2", "affects", "rule/a"),
		e("rule/a", "see_also", "chat:9"),
		e("rule/a", "see_also", "docs/x.md"), // a path, not a key: no live key starts with docs/
		e("rule/a", "see_also", "now/n-1"),
		e("rule/a", "see_also", "rule/x-1130"),
		e("rule/x-1205", "see_also", "rule/x-1100"),
		e("rule/a", "see_also", "global/now/n"),
		e("rule/x-1130", "see_also", "rule/a"),
	}})
	want := []DanglingFix{
		{e("rule/a", "see_also", "rule/x-1130"), FixRepoint, e("rule/a", "see_also", "rule/x-1205"), WhyFamily},
		{e("rule/a", "see_also", "global/rule/h"), FixRepoint, e("rule/a", "see_also", "rule/h"), WhyGlobal},
		{e("rule/a", "see_also", "rule/gone"), FixDelete, store.Link{}, WhyGone},
		{e("rule/gone2", "affects", "rule/a"), FixDelete, store.Link{}, WhyGone},
		{e("rule/a", "see_also", "now/n-1"), FixDelete, store.Link{}, WhyGone},
		{e("rule/x-1205", "see_also", "rule/x-1100"), FixDelete, store.Link{}, WhyGone}, // the newest of its family is itself
		{e("rule/a", "see_also", "global/now/n"), FixDelete, store.Link{}, WhyGone},     // never repointed into now/
		{e("rule/x-1130", "see_also", "rule/a"), FixRepoint, e("rule/x-1205", "see_also", "rule/a"), WhyFamily},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got\n%v\nwant\n%v", got, want)
	}
}

func TestDanglingPrintsAPlanAndApplyDanglingWritesIt(t *testing.T) {
	ctx, s := testCtx, openStore(t)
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
	var plan bytes.Buffer
	d, err := Dangling(ctx, DanglingIn{Roles: setupRoles(t), Store: s, Project: "p", Out: &plan})
	if err != nil || d.Repoint != 1 || d.Deleted != 2 || !strings.HasPrefix(plan.String(), "dangling 3: repoint 1, delete 2\n") {
		t.Fatalf("%+v %v\n%s", d, err, plan.String())
	}
	if o, _, _ := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{}); len(o["rule/a"]) != 2 {
		t.Fatalf("printing the plan changed the edges: %v", o)
	}
	if _, err := ApplyDangling(ctx, ApplyDanglingIn{Store: s, Project: "p", Plan: strings.NewReader("repoint\trule/a\tsee_also\n"), Out: &bytes.Buffer{}}); err == nil || !strings.Contains(err.Error(), "plan line 1") {
		t.Fatalf("a short line: %v", err)
	}
	var out bytes.Buffer
	a, err := ApplyDangling(ctx, ApplyDanglingIn{Store: s, Project: "p", Plan: &plan, Out: &out})
	if err != nil || a.Deleted != 3 || a.Added != 1 || out.String() != "applied: 3 deleted, 1 added\n" {
		t.Fatalf("%+v %v %q", a, err, out.String())
	}
	o, in, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
	if err != nil || !slices.Equal(o["rule/a"], []store.Edge{{P: "see_also", O: "rule/x-1205"}}) || len(in["rule/a"]) != 0 {
		t.Fatalf("after apply: out %v in %v %v", o, in, err)
	}
}

// R7 file and R8 url: a path.ext:N (or :N-M) and an http(s) URL in a value each give (k see_also it); a file inside a URL
// is the URL's, an IP:port, a time and a version are no files, a pointer over 256 bytes is skipped; file:path:N reads as
// path:N, a repo's git:alias@sha:path:N is left to the commit rule.
func TestFindReadsFileLinesAndURLs(t *testing.T) {
	long := "https://example.com/" + strings.Repeat("x", 250)
	got := Find(FindIn{Notes: []store.KV{
		{Key: "rule/a", Value: "at ~/tools/example.sh:104 and internal/store/kv.go:32-34, see https://os.example.dev/releases/a.md:5)."},
		{Key: "tool/b", Value: "addr 10.73.188.66:8090 at 12:18, v0.0.31:2, chat:7; file:docs/x.md:3, git:eng@abc1234:kernel/q.go:9; " + long},
		{Key: "fact/c", Value: "(https://gist.example/x?y=1&z=2), projd/README.md:12."},
	}})
	l := func(s, p, o, rule string) Found { return Found{store.Link{S: s, P: p, O: o}, rule} }
	want := []Found{
		l("rule/a", "see_also", "~/tools/example.sh:104", RuleFile),
		l("rule/a", "see_also", "internal/store/kv.go:32-34", RuleFile),
		l("rule/a", "see_also", "https://os.example.dev/releases/a.md:5", RuleURL),
		l("tool/b", "decided_by", "chat:7", RuleChat),
		l("tool/b", "see_also", "docs/x.md:3", RuleFile),
		l("fact/c", "see_also", "projd/README.md:12", RuleFile),
		l("fact/c", "see_also", "https://gist.example/x?y=1&z=2", RuleURL),
	}
	if !slices.Equal(got.Links, want) {
		t.Fatalf("links:\n%v\nwant\n%v", got.Links, want)
	}
	if got.ByRule[RuleFile] != 4 || got.ByRule[RuleURL] != 2 || got.SeeAlso != 6 {
		t.Fatalf("counts: %+v", got)
	}
}

// Every edge autolink writes says by=src (it was read from a pointer); a second run over the files and URLs finds them
// linked and writes nothing.
func TestAutolinkWritesSourceEdgesBySrcAndOnce(t *testing.T) {
	ctx, s := testCtx, openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE see fact/b, chat:5, example.sh:104, https://x.dev/a", "fact/b": "FACT"}, nil); err != nil {
		t.Fatal(err)
	}
	if out, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: s, Project: "p", Out: &bytes.Buffer{}}); err != nil || out.Failed != 0 || len(out.Found.Links) != 4 {
		t.Fatalf("%+v %v", out, err)
	}
	o, _, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
	want := []store.Edge{{P: "decided_by", O: "chat:5", By: "src"}, {P: "see_also", O: "example.sh:104", By: "src"}, {P: "see_also", O: "fact/b", By: "src"},
		{P: "see_also", O: "https://x.dev/a", By: "src"}}
	if err != nil || !slices.Equal(o["rule/a"], want) {
		t.Fatalf("%+v %v", o["rule/a"], err)
	}
	again, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: s, Project: "p", Out: &bytes.Buffer{}})
	if err != nil || len(again.Found.Links) != 0 || again.Found.Already != 4 {
		t.Fatalf("a second run: %+v %v", again.Found, err)
	}
}

// What pointers does not take: a sentence's closing bracket and punctuation (a URL's own bracket stays), a bare scheme,
// brackets and braces around a URL, an address's host:port, the tail of a Windows path.
func TestPointersReadOnlyWhatIsAPointer(t *testing.T) {
	for in, want := range map[string][2][]string{
		"see https://en.wikipedia.org/wiki/Foo_(bar).": {nil, {"https://en.wikipedia.org/wiki/Foo_(bar)"}},
		"(see https://x.dev/a), then":                  {nil, {"https://x.dev/a"}},
		"see https://. or https://)":                   {nil, nil},
		"[https://a.dev/b] {https://a.dev/c}|x":        {nil, {"https://a.dev/b", "https://a.dev/c"}},
		"mail bob@b.co:5 or C:\\src\\kv.go:32":         {nil, nil},
		"a.md:1 a.md:1, b.yml:2-3":                     {{"a.md:1", "b.yml:2-3"}, nil},
		"https://x.dev/" + strings.Repeat("a", 256-len("https://x.dev/")) + " and https://y.dev/" + strings.Repeat("b", 257-len("https://y.dev/")): {nil, {"https://x.dev/" + strings.Repeat("a", 256-len("https://x.dev/"))}},
		"http://a.dev,https://b.dev/x, http://c.dev": {nil, {"http://a.dev", "https://b.dev/x", "http://c.dev"}},
	} {
		files, urls := pointers(in)
		if !slices.Equal(files, want[0]) || !slices.Equal(urls, want[1]) {
			t.Errorf("%q: files %q urls %q, want %q %q", in, files, urls, want[0], want[1])
		}
	}
}

// An export keeps each edge's by (--from runs on what the store would answer), and --dry over it shows the first 20 edges.
func TestExportKeepsByAndDryShowsTwenty(t *testing.T) {
	var notes []string
	for i := range 21 {
		notes = append(notes, fmt.Sprintf(`{"key":"fact/n%02d","value":"at a.md:%d","time":"2026-12-06T10:00:00Z"}`, i, i+1))
	}
	notes = append(notes, `{"key":"rule/a","value":"A","time":"2026-12-06T10:00:00Z","out":[{"p":"see_also","o":"x.md:1","by":"src"}],"in":[{"s":"rule/b","p":"affects","by":"m"}]}`)
	ex, err := ReadExport(strings.NewReader("[" + strings.Join(notes, ",") + "]"))
	if err != nil {
		t.Fatal(err)
	}
	out, in, err := ex.KVEdges(testCtx, "", []string{"rule/a"}, time.Time{})
	if err != nil || !slices.Equal(out["rule/a"], []store.Edge{{P: "see_also", O: "x.md:1", By: "src"}}) || !slices.Equal(in["rule/a"], []store.Edge{{S: "rule/b", P: "affects", By: "m"}}) {
		t.Fatalf("%+v %+v %v", out, in, err)
	}
	var dry bytes.Buffer
	if _, err := Autolink(testCtx, AutolinkIn{Store: ex, Dry: true, Prefixes: []string{"fact/"}, Out: &dry}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(dry.String(), "\n"), "\n")
	if len(lines) != 1+8+20 || !strings.HasPrefix(lines[0], "keys 21, edges found 21") || lines[len(lines)-1] != "fact/n19\tsee_also\ta.md:20\tfile" {
		t.Fatalf("%d lines:\n%s", len(lines), dry.String())
	}
}
