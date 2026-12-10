// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// The MCP server sends its project's root as the cwd of its kv calls, and the api names the cwd's project with the store
// as the root cache even when the call names its project: a project is known by path once its MCP server was used
// (store/projectpath_words.md). The resolver is a fake: no repository, no git.
func TestMCPCallsRecordTheProjectsRoot(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	keyB := "b0b0b0b" + strings.Repeat("4", 33)
	var mu sync.Mutex
	var seen []string
	fake := func(cwd string, c project.Cache) project.ID {
		mu.Lock()
		seen = append(seen, cwd)
		mu.Unlock()
		c.PutRootKey(cwd, keyB) // what project.FromCwd does for a repository: the cache learns the root
		return project.ID{Key: keyB, Name: filepath.Base(cwd), Root: cwd}
	}
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Serve(api.ServeIn{Svc: &search.Service{Store: st}, FromCwd: fake})}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	srv := newServerFor(api.NewClient(sock), "test", project.ID{Key: keyB, Name: "beta", Root: "/ws/beta"})
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"kv_write", map[string]any{"set": map[string]any{"island/b": "B"}}},
		{"kv_read", map[string]any{"keys": []any{"island/b"}}},
		{"kv_search", map[string]any{"query": "island", "mode": "fts"}},
		{"kv_link", map[string]any{"add": []any{map[string]any{"s": "island/b", "p": "see_also", "o": "chat:1"}}}},
	} {
		if text, isErr := callTool(t, srv, c.tool, c.args); isErr {
			t.Fatalf("%s: %s", c.tool, text)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 4 || slices.ContainsFunc(seen, func(s string) bool { return s != "/ws/beta" }) {
		t.Fatalf("the cwd each call sent: %v", seen)
	}
	if key, ok := st.RootKey("/ws/beta"); !ok || key != keyB {
		t.Fatalf("the root cache after the calls: %q %v", key, ok)
	}
}
