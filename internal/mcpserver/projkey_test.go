// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// gitRepo makes a repository with one commit and returns its root, spelled resolved.
func gitRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "a"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// serveStore serves the api over a unix socket on st, as the chatlog server does, and returns a client of it.
func serveStore(t *testing.T, st *store.Store) *api.Client {
	t.Helper()
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	return api.NewClient(sock)
}

// A repository whose root commit changed (its history was replaced) keeps the key the store's root cache recorded for
// its root: the hooks and the CLI resolve with that cache and read the project's notes there. The MCP server's default
// project for the same directory must be that key too, or a kv call with no project reads an empty project.
func TestProjkeyMCPDefaultIsTheKeyTheHooksAndCLIUse(t *testing.T) {
	root := gitRepo(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	older := strings.Repeat("0f178bac", 5) // the root commit the cache recorded before the history was replaced
	st.PutRootKey(root, older)
	// what a hook or the CLI resolves in its own process: the cache first (project.TestTheCacheSavesWalkingTheHistory)
	if k, ok := st.RootKey(root); !ok || k != older {
		t.Fatalf("the root cache: %q %v", k, ok)
	}
	c := serveStore(t, st)
	got := hereOf(c, root)
	if got.Key != older || got.Root != root {
		t.Fatalf("the MCP server's project for %s: %+v, the hooks and the CLI use %s", root, got, older)
	}
	if git, err := project.RootCommit(root); err != nil || git == older {
		t.Fatalf("the fixture: git names %q (%v), which must differ from the cached key", git, err)
	}
}

// A server built for a given project (newServerFor, as a test or the channel builds it) works in that project by
// default: its requests mark it as the caller's own, so a first write there is taken even when the store has never seen
// the project, as a server started in that directory (hereOf) takes it.
func TestNewServerForMarksItsProjectOwn(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := newServerFor(serveStore(t, st), "test", project.ID{Key: "p", Name: "p"})
	if text, isErr := callTool(t, srv, "kv_write", map[string]any{"set": map[string]any{"a/b": "v"}}); isErr {
		t.Fatalf("a first write in the server's own project: %s", text)
	}
}

// rolesOf says on its log, in one line, that a failed read of the roles falls back to the defaults; a read that
// answers, or no client, says nothing.
func TestRolesOfLogsAFailedRead(t *testing.T) {
	for _, c := range []struct {
		name   string
		client func(t *testing.T) *api.Client
		want   int // lines on the log
	}{
		{"no server on the socket", func(t *testing.T) *api.Client {
			return api.NewClient(filepath.Join(testenv.SockDir(t), "none.sock"))
		}, 1},
		{"a server that answers", func(t *testing.T) *api.Client {
			st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { st.Close() })
			c := serveStore(t, st)
			c.Own = "p" // the roles of the server's own project, as newServerFor marks it
			return c
		}, 0},
		{"no client", func(*testing.T) *api.Client { return nil }, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var log strings.Builder
			rolesOf(c.client(t), "p", &log)
			if n := strings.Count(log.String(), "\n"); n != c.want || n == 1 && !strings.Contains(log.String(), "the defaults") {
				t.Fatalf("log %q, want %d line(s) naming the defaults", log.String(), c.want)
			}
		})
	}
}
