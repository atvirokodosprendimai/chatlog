// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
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

func TestKVAutolinkCommand(t *testing.T) {
	dir, st := ownStore(t)
	if _, err := st.KVWrite(context.Background(), "p", map[string]string{"rule/a": "RULE see fact/b", "fact/b": "FACT x", "fact/c": "SUPERSEDED see chat:9", "now/x": "STATE"}, nil); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--dry", "--project", "p"); err != nil ||
		out != "keys 4, edges found 2 (supersedes 0, see_also 2)\nfact/c\tsee_also\tchat:9\nrule/a\tsee_also\tfact/b\n" { // chat:9 is no key: it stays the object
		t.Fatalf("dry, the default prefixes: %v\n%q", err, out)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "rule/", "fact/b"); err != nil ||
		out != "keys 2, edges found 1 (supersedes 0, see_also 1)\nbatch 1: ok\n" {
		t.Fatalf("named prefixes: %v\n%q", err, out)
	}
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "fact/c"); err != nil || !strings.HasSuffix(out, "batch 1: ok\n") {
		t.Fatalf("a SUPERSEDED note that names a pointer links (it was refused on every run before):\n%v %s", err, out)
	}
}

func TestKVAutolinkSimilarCommand(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	if _, err := st.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE a", "rule/b": "RULE b", "fact/c": "FACT c", "now/x": "STATE"}, nil); err != nil {
		t.Fatal(err)
	}
	heads, err := st.KVHeads(ctx, "p", "")
	if err != nil {
		t.Fatal(err)
	}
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
	if out, err := runOwn(t, dir, kvCmd(), "kv", "autolink", "--project", "p", "--similar", "--k", "1", "--min-score", "0.5"); err != nil || !strings.HasSuffix(out, "batch 1: ok\n") {
		t.Fatalf("write: %v\n%s", err, out)
	}
	if out, err := runOwn(t, t.TempDir(), kvCmd(), "kv", "autolink", "--project", "p", "--similar", "--dry"); err == nil || !strings.Contains(err.Error(), "no vectors at") {
		t.Fatalf("no kv-vectors: %v\n%s", err, out)
	}
}

func TestKVSweepCommand(t *testing.T) {
	dir, st := ownStore(t)
	if _, err := st.KVWrite(context.Background(), "p", map[string]string{"now/x": "STATE", "rule/a": "RULE"}, nil); err != nil {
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
