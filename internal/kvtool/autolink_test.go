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
	want := []store.Link{
		{S: "rule/a", P: "see_also", O: "chat:12"},
		{S: "rule/a", P: "see_also", O: "chatlog@0074db3f"},
		{S: "rule/a", P: "see_also", O: "fact/b"},
		{S: "rule/a", P: "supersedes", O: "fact/b"},
		{S: "tool/c", P: "see_also", O: "chat:7"},
		{S: "tool/c", P: "see_also", O: "webshop@0074db3"},
	}
	if !slices.Equal(got.Links, want) {
		t.Fatalf("links:\n%v\nwant\n%v", got.Links, want)
	}
	if got.Keys != 3 || got.Supersedes != 1 || got.SeeAlso != 5 {
		t.Fatalf("counts: %+v", got)
	}
	if none := Find(FindIn{Notes: []store.KV{{Key: "rule/a", Value: "webshop@0074db3"}}}); len(none.Links) != 0 {
		t.Fatalf("with no alias known, alias@sha names nothing: %v", none.Links)
	}
}

func TestAutolinkWritesTheEdgesAndOneRefusedBatchDoesNotStopTheOthers(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE see fact/b", "fact/b": "SUPERSEDED see chat:5"}, nil); err != nil {
		t.Fatal(err)
	}
	var dry bytes.Buffer
	if out, err := Autolink(ctx, AutolinkIn{Store: s, Project: "p", Dry: true, Out: &dry}); err != nil || out.Failed != 0 {
		t.Fatalf("dry: %+v %v", out, err)
	}
	if want := "keys 2, edges found 2 (supersedes 1, see_also 1)\nchat:5\tsupersedes\tfact/b\nrule/a\tsee_also\tfact/b\n"; dry.String() != want {
		t.Fatalf("dry:\n%q\nwant\n%q", dry.String(), want)
	}
	if o, _, _ := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{}); len(o["rule/a"]) != 0 {
		t.Fatalf("a dry run wrote edges: %v", o)
	}
	var buf bytes.Buffer
	out, err := Autolink(ctx, AutolinkIn{Store: s, Project: "p", Out: &buf, Batch: 1})
	if err != nil || out.Failed != 1 || out.Found.Keys != 2 {
		t.Fatalf("%+v %v\n%s", out, err, buf.String())
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "batch 1: ") || strings.HasSuffix(lines[1], ": ok") || lines[2] != "batch 2: ok" {
		t.Fatalf("one line per batch, the refused one with its error:\n%s", buf.String())
	}
	o, _, err := s.KVEdges(ctx, "p", []string{"rule/a"}, time.Time{})
	if err != nil || !slices.Equal(o["rule/a"], []store.Edge{{P: "see_also", O: "fact/b"}}) {
		t.Fatalf("the edge did not land: %v %v", o, err)
	}
}
