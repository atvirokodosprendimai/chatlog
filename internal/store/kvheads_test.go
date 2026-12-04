// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// KVHeads is the scope of every read by rid: a project's own note of a key hides the global one, a global note it does
// not hold shows, a deleted key does not, a prefix under global/ reads the global notes alone; each with its last rid.
func TestKVHeadsAreTheLastLiveRowInTheProjectsScope(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, GlobalProject, map[string]string{"rule/a": "global a", "rule/g": "global g"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "old own a", "rule/d": "to delete", "fact/f": "f"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", map[string]string{"rule/a": "own a"}, []string{"rule/d"}); err != nil {
		t.Fatal(err)
	}
	show := func(hs []KVHead) string {
		var b strings.Builder
		for _, h := range hs {
			fmt.Fprintf(&b, "%s=%s@%s;", h.Key, h.Value, h.Project)
		}
		return b.String()
	}
	hs, err := s.KVHeads(ctx, "p", "")
	if err != nil || show(hs) != "fact/f=f@p;rule/a=own a@p;rule/g=global g@global;" {
		t.Fatalf("%s %v", show(hs), err)
	}
	if got, _ := s.KVLatest(ctx, "p", []int64{hs[1].Rid}, ""); got[hs[1].Rid].Value != "own a" {
		t.Fatalf("rid %d is not rule/a's last row: %v", hs[1].Rid, got)
	}
	if hs, err := s.KVHeads(ctx, "p", "rule/"); err != nil || show(hs) != "rule/a=own a@p;rule/g=global g@global;" {
		t.Fatalf("rule/: %s %v", show(hs), err)
	}
	if hs, err := s.KVHeads(ctx, "p", GlobalPrefix); err != nil || show(hs) != "rule/a=global a@global;rule/g=global g@global;" {
		t.Fatalf("global/: %s %v", show(hs), err)
	}
}

// AllAliases is every project's aliases in one read, the same names Projects lists one project at a time.
func TestAllAliasesIsWhatProjectsLists(t *testing.T) {
	ctx, s := context.Background(), open(t)
	putKeyed(t, s, keyA, "app", 1, "a1")
	putKeyed(t, s, keyB, "other", 2, "b1")
	if err := s.AddAlias(ctx, "app", "gateway-N"); err != nil {
		t.Fatal(err)
	}
	all, err := s.AllAliases(ctx)
	if err != nil || strings.Join(all, " ") != "app other gateway-N" {
		t.Fatalf("%q %v", all, err)
	}
	ps, err := s.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, p := range ps {
		listed = append(listed, p.Aliases...)
	}
	if len(listed) != len(all) {
		t.Fatalf("Projects %q, AllAliases %q", listed, all)
	}
}
