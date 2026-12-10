// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// crossEdge: p holds rule/a and links it to rule/b of project q (o_project); p holds no rule/b of its own.
func crossEdge(t *testing.T) (context.Context, *store.Store) {
	t.Helper()
	ctx, s := context.Background(), openStore(t)
	if err := s.AddAlias(ctx, "eeee555"+strings.Repeat("0", 33), "q"); err != nil {
		t.Fatal(err)
	}
	for p, k := range map[string]string{"q": "rule/b", "p": "rule/a"} {
		if _, err := s.KVWrite(ctx, p, map[string]string{k: "v"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "see_also", O: "rule/b", OProject: "q"}}, nil); err != nil {
		t.Fatal(err)
	}
	return ctx, s
}

// An edge into another project's key is not judged against this project's keys: not dangling, nothing to fix.
func TestDanglingSkipsAnEdgeIntoAnotherProject(t *testing.T) {
	ctx, s := crossEdge(t)
	var plan bytes.Buffer
	if d, err := Dangling(ctx, DanglingIn{Store: s, Project: "p", Out: &plan}); err != nil || len(d.Fixes) != 0 {
		t.Fatalf("%+v %v %s", d, err, plan.String())
	}
}

// A neighbour across projects counts as a link, but is not this project's key of the same name.
func TestNeighboursOfAnEdgeIntoAnotherProjectAreNotThisProjectsKey(t *testing.T) {
	ctx, s := crossEdge(t)
	got, err := neighbours(ctx, s, "p", []store.KVHead{{Key: "rule/a"}})
	if err != nil || len(got["rule/a"]) != 1 || slices.Contains(got["rule/a"], "rule/b") {
		t.Fatalf("%v %v", got, err)
	}
}
