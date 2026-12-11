// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// PROMISE: one directory is one chatlog project key, whichever caller resolves it. The MCP server's default project
// (hereOf), the forwarded hook (api.Client.ProjectOf of a cacheless Resolve), the CLI and the local hook
// (project.Resolve with the store as the root cache) and an MCP kv_read with no project all name the same key: the
// key the store's root cache holds for the repository root when it holds one (even one older than git's current root
// commit, after the history was replaced), else git's root commit, else "path:<dir>" outside a repository.
//
// CHATLOG_PROJECT is not tested here: Resolve reads it from the process environment, and a test in this package must
// not call t.Setenv.
//
// package project keeps a process-wide memo by root, so every row builds its own fresh repository, and the cacheless
// callers (hereOf, the hook forward, the MCP server built on hereOf) run before the CLI cell, whose cache read would
// store the cached key in that memo and hide a miss.
func TestProjkeyMatrix(t *testing.T) {
	older := strings.Repeat("0f178bac", 5) // a root commit the cache recorded before the history was replaced
	rows := []struct {
		name string
		// fixture makes the directory a caller stands in and the key every caller must give, caching in st as the row needs
		fixture func(t *testing.T, st *store.Store) (dir, want string)
	}{
		{"a/repo root, cache holds older", func(t *testing.T, st *store.Store) (string, string) {
			root := gitRepo(t)
			st.PutRootKey(root, older)
			return root, older
		}},
		{"b/subdirectory, cache holds older", func(t *testing.T, st *store.Store) (string, string) {
			root := gitRepo(t)
			st.PutRootKey(root, older)
			sub := filepath.Join(root, "a", "b")
			if err := os.MkdirAll(sub, 0o700); err != nil {
				t.Fatal(err)
			}
			return sub, older
		}},
		{"c/repo, no cache entry", func(t *testing.T, st *store.Store) (string, string) {
			root := gitRepo(t)
			git, err := project.RootCommit(root)
			if err != nil {
				t.Fatal(err)
			}
			return root, git
		}},
		{"d/no repository", func(t *testing.T, st *store.Store) (string, string) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			return dir, "path:" + dir
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			dir, want := row.fixture(t, st)
			c := serveStore(t, st)

			// the cacheless callers first (see the PROMISE)
			here := hereOf(c, dir)
			if here.Key != want {
				t.Errorf("%s: hereOf (the MCP default) gives %q, want %q", row.name, here.Key, want)
			}
			if got := c.ProjectOf(context.Background(), project.Resolve(dir, nil)).Key; got != want {
				t.Errorf("%s: ProjectOf(Resolve(dir, nil)) (the hook forward) gives %q, want %q", row.name, got, want)
			}
			srv := newServerFor(c, "test", here)
			if text, isErr := callTool(t, srv, "kv_write", map[string]any{"project": want, "set": map[string]any{"matrix/k": "v"}}); isErr {
				t.Fatalf("%s: kv_write under project %s: %s", row.name, want, text)
			}
			text, isErr := callTool(t, srv, "kv_read", map[string]any{"keys": []any{"matrix/k"}})
			if isErr || !strings.Contains(text, "matrix/k") {
				t.Errorf("%s: an MCP kv_read with no project (default %q) misses the note written under %q: %s", row.name, here.Key, want, text)
			}
			// the CLI and the local hook: the store as the root cache
			if got := project.Resolve(dir, st).Key; got != want {
				t.Errorf("%s: Resolve(dir, store) (the CLI) gives %q, want %q", row.name, got, want)
			}
		})
	}
}
