// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// runOwn runs one command under a root that has the data-dir flag, as main registers it, and returns what it printed.
func runOwn(t *testing.T, dir string, c *cli.Command, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := &cli.Command{Name: "chatlog", Writer: &out, ErrWriter: &out, Flags: []cli.Flag{&cli.StringFlag{Name: "data-dir"}}, Commands: []*cli.Command{c}}
	err := root.Run(context.Background(), append([]string{"chatlog", "--data-dir", dir}, args...))
	return out.String(), err
}

// ownStore opens the store of a fresh data dir; the caller closes it before a command runs.
func ownStore(t *testing.T) (string, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, st
}

// autolinkRoles writes the roles autolink reads with no prefix named (none by default), made up for this store.
func autolinkRoles(t *testing.T, st *store.Store) {
	t.Helper()
	if _, err := st.KVWrite(context.Background(), store.GlobalProject, map[string]string{"system/autolink": "rule/ fact/ now/", "system/link_never": "now/"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestKVAutolinkCommand(t *testing.T) {
	dir, st := ownStore(t)
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", map[string]string{"rule/a": "RULE see fact/b", "fact/b": "FACT x", "fact/c": "SUPERSEDED see chat:9", "now/x": "STATE"}, nil); err != nil {
		t.Fatal(err)
	}
	autolinkRoles(t, st)
	st.Close()
	rules := func(named, chat int) string {
		return fmt.Sprintf("rule named: %d\nrule wording: 0\nrule repeat: 0\nrule chat: %d\nrule commit: 0\nrule family: 0\nrule file: 0\nrule url: 0\n", named, chat)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--dry", "--project", "p"); err != nil ||
		out != "keys 4, edges found 2 (supersedes 0, decided_by 1, see_also 1), already linked 0\n"+rules(1, 1)+"fact/c\tdecided_by\tchat:9\tchat\nrule/a\tsee_also\tfact/b\tnamed\n" {
		t.Fatalf("dry, the default prefixes: %v\n%q", err, out)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "rule/", "fact/b"); err != nil ||
		out != "keys 2, edges found 1 (supersedes 0, decided_by 0, see_also 1), already linked 0\n"+rules(1, 0)+"write: ok, 1 edges\n" {
		t.Fatalf("named prefixes: %v\n%q", err, out)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "fact/c"); err != nil || !strings.HasSuffix(out, "write: ok, 1 edges\n") {
		t.Fatalf("a SUPERSEDED note that names a pointer links (it was refused on every run before):\n%v %s", err, out)
	}
}

// A run with --undo-file, then --undo of that file, leaves the edges as they were; --dangling prints a plan, --apply
// writes it; each step's edges are read back from the store.
func TestKVAutolinkUndoAndDanglingCommands(t *testing.T) {
	ctx := store.WithOwn(context.Background(), "p") // the fixture's writer works in p
	dir, st := ownStore(t)
	if _, err := st.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE see fact/b", "fact/b": "FACT x"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "see_also", O: "global/fact/b"}, {S: "rule/a", P: "applies_to", O: "rule/gone"}}, nil); err != nil {
		t.Fatal(err)
	}
	autolinkRoles(t, st)
	st.Close()
	edges := func() []store.Edge {
		t.Helper()
		s, err := store.Open(filepath.Join(dir, "chatlog.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		o, _, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return o["rule/a"]
	}
	hand := []store.Edge{{P: "applies_to", O: "rule/gone"}, {P: "see_also", O: "global/fact/b"}}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--undo", "x", "--dangling"}, "one at a time"},
		{[]string{"--apply", "x", "--dangling"}, "one at a time"},
		{[]string{"--all"}, "--all goes with --dry"},
		{[]string{"--dangling", "--undo-file", filepath.Join(dir, "u")}, "goes with the plain autolink run"},
		{[]string{"--dry", "--undo-file", filepath.Join(dir, "u")}, "--dry writes nothing"},
		{[]string{"--apply", "x", "--dry"}, "--dry writes nothing"},
		{[]string{"--undo", ""}, "name a file"},
		{[]string{"--undo-file", ""}, "names a file"},
		{[]string{"--dangling", "rule/"}, "take no prefixes"},
		{[]string{"--from", "x"}, "with --dry or --dangling"},
	} {
		if _, err := runOwn(t, dir, kvCmd(), append([]string{"kv", "autolink", "--project", "p"}, c.args...)...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	if got := edges(); !slices.Equal(got, hand) {
		t.Fatalf("a refused command changed the edges: %v", got)
	}
	undo := filepath.Join(dir, "undo.ndjson")
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--undo-file", undo); err != nil || !strings.HasSuffix(out, "write: ok, 1 edges\n") {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := edges(); len(got) != 3 || !slices.Contains(got, store.Edge{P: "see_also", O: "fact/b", By: "src"}) {
		t.Fatalf("the run's edge did not land: %v", got)
	}
	if _, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--undo-file", undo); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("an undo file is never written over: %v", err)
	}
	nothing := filepath.Join(dir, "nothing.ndjson")
	if _, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--undo-file", nothing); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(nothing); !os.IsNotExist(err) {
		t.Fatalf("a run that wrote nothing left an undo file: %v", err)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--undo", undo); err != nil || out != "deleted 1 edges\n" {
		t.Fatalf("undo: %v %q", err, out)
	}
	if got := edges(); !slices.Equal(got, hand) {
		t.Fatalf("after undo: %v", got)
	}
	out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--dangling")
	if err != nil || out != "dangling 2: repoint 1, delete 1\ndelete\trule/a\tapplies_to\trule/gone\t\t\tgone\nrepoint\trule/a\tsee_also\tglobal/fact/b\trule/a\tfact/b\tglobal\n" {
		t.Fatalf("dangling: %v %q", err, out)
	}
	plan := filepath.Join(dir, "plan.tsv")
	if err := os.WriteFile(plan, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--apply", plan); err != nil || out != "applied: 2 deleted, 1 added\n" {
		t.Fatalf("apply: %v %q", err, out)
	}
	if got := edges(); !slices.Equal(got, []store.Edge{{P: "see_also", O: "fact/b"}}) { // the run's src edge was undone; the repoint is a hand edge's, by unknown
		t.Fatalf("after apply: %v", got)
	}
}

func TestKVAutolinkSimilarCommand(t *testing.T) {
	ctx := store.WithOwn(context.Background(), "p") // the fixture's writer works in p
	dir, st := ownStore(t)
	if _, err := st.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE a", "rule/b": "RULE b", "fact/c": "FACT c", "now/x": "STATE"}, nil); err != nil {
		t.Fatal(err)
	}
	heads, err := st.KVHeads(ctx, "p", "")
	if err != nil {
		t.Fatal(err)
	}
	autolinkRoles(t, st)
	st.Close()
	vecs, err := vector.Open(filepath.Join(dir, "kv-vectors")) // as the server writes them
	if err != nil {
		t.Fatal(err)
	}
	at := map[string][]float32{"rule/a": {1, 0}, "rule/b": {0.9, 0.1}, "fact/c": {0, 1}, "now/x": {1, 0.01}}
	for _, h := range heads {
		if err := vecs.Add(ctx, h.Rid, at[h.Key]); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--k", "2"}, "--k goes with --similar"},
		{[]string{"--similar"}, "--similar writes only with --min-score"},
		{[]string{"--similar", "--min-score", "NaN"}, "--min-score is a cosine"},
		{[]string{"--similar", "--k", "0", "--dry"}, "--k: 1 or more"},
		{[]string{"--clusters", "--dry"}, "--clusters goes with --similar"},
		{[]string{"--similar", "--clusters", "--min-score", "0.5"}, "--clusters goes with --dry"},
	} {
		if _, err := runOwn(t, dir, kvCmd(), append([]string{"kv", "autolink", "--project", "p"}, c.args...)...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%v: %v, want %q", c.args, err, c.want)
		}
	}
	out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--similar", "--dry", "--k", "1")
	if err != nil || !strings.HasPrefix(out, "keys 3, with fewer than 5 links: 3, no_vector 0, candidate edges 2 (score >= 0.00: 2), pairs found from both ends 1\n") ||
		!strings.Contains(out, "\trule/a\trule/b\n") {
		t.Fatalf("dry: %v\n%s", err, out)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--similar", "--dry", "--all", "--clusters", "--k", "1", "--min-score", "0.5"); err != nil ||
		!strings.HasSuffix(out, "clusters of the pairs above: 1\ncluster 1: 2 keys, scores 0.994..0.994\n\trule/a: RULE a\n\trule/b: RULE b\n") {
		t.Fatalf("dry clusters: %v\n%s", err, out)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--similar", "--k", "1", "--min-score", "0.5"); err != nil || !strings.HasSuffix(out, "batch 1: ok\n") {
		t.Fatalf("write: %v\n%s", err, out)
	}
	if out, err := runOwn(t, t.TempDir(), kvCmd(), "kv", "autolink", "--project", "p", "--similar", "--dry"); err == nil || !strings.Contains(err.Error(), "no vectors at") {
		t.Fatalf("no kv-vectors: %v\n%s", err, out)
	}
}

func TestKVSweepCommand(t *testing.T) {
	dir, st := ownStore(t)
	if _, err := st.KVWrite(context.Background(), store.GlobalProject, map[string]string{"system/stale": "now/"}, nil); err != nil { // now/ goes old (a role)
		t.Fatal(err)
	}
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", map[string]string{"now/x": "STATE", "rule/a": "RULE"}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	later := kvCmdWith(func() time.Time { return time.Now().Add(4 * 24 * time.Hour) })
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--dry"}, "dry 1 p: 1\n"},
		{[]string{"--min-age", "5"}, "dry 0 \n"},
		{nil, "swept 1 p: 1\n"},
		{nil, "dry 0 \n"},
	} {
		if out, err := runOwn(t, dir, later, append([]string{"kv", "sweep"}, c.args...)...); err != nil || out != c.want {
			t.Fatalf("kv sweep %v: %v\n%q, want %q", c.args, err, out, c.want)
		}
	}
}

// A store-direct command (kv sweep reads the store itself) reads a relative --project from the cwd's root, as a
// request through the server does: ../b from a names b, its sibling in the workspace; an unknown path is refused.
func TestKVSweepRelativeProject(t *testing.T) {
	t.Setenv("CHATLOG_PROJECT", "")
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(ws, "a"), filepath.Join(ws, "b")
	for _, d := range []string{a, b} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dir, st := ownStore(t)
	keyA, keyB := strings.Repeat("a1", 20), strings.Repeat("b2", 20)
	st.PutRootKey(a, keyA)
	st.PutRootKey(b, keyB)
	if _, err := st.KVWrite(context.Background(), store.GlobalProject, map[string]string{"system/stale": "now/"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(store.WithOwn(context.Background(), keyB), keyB, map[string]string{"now/x": "STATE"}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	t.Chdir(a)
	later := kvCmdWith(func() time.Time { return time.Now().Add(4 * 24 * time.Hour) })
	if out, err := runOwn(t, dir, later, "kv", "sweep", "--dry", "--project", "../b"); err != nil || out != "dry 1 ["+keyB[:7]+"]: 1\n" {
		t.Fatalf("kv sweep --project ../b from a: %v\n%q", err, out)
	}
	if out, err := runOwn(t, dir, later, "kv", "sweep", "--dry", "--project", "../nowhere"); err == nil {
		t.Fatalf("kv sweep --project ../nowhere: no refusal\n%q", out)
	}
}

// TestAutolinkHint: a run with no prefix given and none in the autolink role says so on one line; any prefix, given or
// from the role, says nothing.
func TestAutolinkHint(t *testing.T) {
	type in struct {
		given []string
		role  string
	}
	for _, c := range []struct {
		in  in
		out string
	}{
		{in{nil, ""}, "no autolink prefixes: set the role system/autolink (docs/system.md) or pass prefixes"},
		{in{[]string{"memo/"}, ""}, ""},
		{in{nil, "memo/ zone/"}, ""},
	} {
		var notes []system.Note
		if c.in.role != "" {
			notes = append(notes, system.Note{Key: "system/autolink", Value: c.in.role})
		}
		if got := autolinkHint(c.in.given, resolved(notes...).Roles); got != c.out {
			t.Errorf("%+v: %q, want %q", c.in, got, c.out)
		}
	}
}

// TestSweepHint: a sweep that found nothing with no stale prefix says so on one line; a stale prefix, a swept key or a
// held key says nothing.
func TestSweepHint(t *testing.T) {
	type in struct {
		out  kvtool.SweepOut
		role string
	}
	for _, c := range []struct {
		in  in
		out string
	}{
		{in{kvtool.SweepOut{Dry: true}, ""}, "no stale prefixes and nothing past an expiry to sweep: set the role system/stale (docs/system.md) to sweep old notes"},
		{in{kvtool.SweepOut{Dry: true}, "memo/"}, ""},
		{in{kvtool.SweepOut{N: 1, Projects: []kvtool.ProjectKeys{{Project: "p", Keys: []string{"memo/a"}}}}, ""}, ""},
		{in{kvtool.SweepOut{Dry: true, Skipped: 1}, ""}, ""},
	} {
		var notes []system.Note
		if c.in.role != "" {
			notes = append(notes, system.Note{Key: "system/stale", Value: c.in.role})
		}
		if got := sweepHint(c.in.out, resolved(notes...).Roles); got != c.out {
			t.Errorf("%+v: %q, want %q", c.in, got, c.out)
		}
	}
}
