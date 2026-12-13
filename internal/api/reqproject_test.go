// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A request naming its cwd's project by that project's new literal (unknown to the store) and sending no own header, as
// the CLI does, works there: the cwd's key is the caller's own. With an own header naming another project the literal
// is an unknown word and refused: the header's own is the request's one own project.
func TestRequestProjectNamedWithoutHeaderTakesTheCwdAsOwn(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	lit := func(string, project.Cache) project.ID { return project.ID{Key: "agent-y", Name: "agent-y"} }
	ctx, p := requestProject(context.Background(), lit, st, "agent-y", "/w/lit")
	if key, err := st.ResolveProject(ctx, p); err != nil || key != "agent-y" {
		t.Fatalf("its own literal named without the header: %q -> %q %v", p, key, err)
	}
	var withHeader context.Context
	req := httptest.NewRequest("POST", "http://chatlog/kv/read", nil)
	req.Header.Set(OwnProjectHeader, "agent-z")
	ownMarked(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { withHeader = r.Context() })).ServeHTTP(httptest.NewRecorder(), req)
	ctx, p = requestProject(withHeader, lit, st, "agent-y", "/w/lit")
	if key, err := st.ResolveProject(ctx, p); !errors.Is(err, store.ErrUnknownProject) {
		t.Fatalf("a literal not the header's own: want it refused as unknown, got %q -> %q %v", p, key, err)
	}
}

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
	// a worktree of beta, its root not yet in the cache, naming beta by a path relative to it (as the CLI sends it: no own
	// header): beta is its own project, so its root is recorded
	wt := func(string, project.Cache) project.ID {
		return project.ID{Key: keyB, Name: "beta", Root: "/ws/beta-wt"}
	}
	if _, p := requestProject(ctx, wt, st, "../beta", "/ws/beta-wt"); p != keyB {
		t.Fatalf("beta by path from its worktree: %q", p)
	}
	if k, ok := st.RootKey("/ws/beta-wt"); !ok || k != keyB {
		t.Fatalf("its own project named by a relative path: root recorded %q %v", k, ok)
	}
}
