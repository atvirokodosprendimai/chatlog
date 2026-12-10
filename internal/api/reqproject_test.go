// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A request's cwd root is recorded only when the cwd's project is the project the request names (or it names none): a
// caller in folder beta naming project alpha must not teach the cache that beta is alpha's, or anything. A project named
// by its path (the label a uses row shows) reads that project. The resolver is a fake: no repository, no git.
func TestRequestProjectRecordsOnlyItsOwnRootAndTakesAPath(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	keyA, keyB := "a1a1a1a"+strings.Repeat("1", 33), "b2b2b2b"+strings.Repeat("2", 33)
	if err := st.AddAlias(ctx, keyA, "alpha"); err != nil {
		t.Fatal(err)
	}
	st.PutRootKey("/ws/alpha", keyA)
	fake := func(cwd string, c project.Cache) project.ID {
		if c != nil {
			c.PutRootKey(cwd, keyB) // a resolver that writes what it is given: the api must give it nothing to write to
		}
		return project.ID{Key: keyB, Name: "beta", Root: "/ws/beta"}
	}
	if _, p := requestProject(ctx, fake, st, "alpha", "/ws/beta"); p != keyA && p != "alpha" {
		t.Fatalf("alpha named from beta: %q", p)
	}
	if k, ok := st.RootKey("/ws/beta"); ok {
		t.Fatalf("a caller naming another project recorded its root: %s", k)
	}
	if _, p := requestProject(ctx, fake, st, "", "/ws/beta"); p != keyB {
		t.Fatalf("no name: %q", p)
	}
	if k, ok := st.RootKey("/ws/beta"); !ok || k != keyB {
		t.Fatalf("its own root: %q %v", k, ok)
	}
	if _, p := requestProject(ctx, fake, st, "../alpha", "/ws/beta"); p != keyA {
		t.Fatalf("alpha by path from beta: %q", p)
	}
}
