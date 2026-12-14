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
