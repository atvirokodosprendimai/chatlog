// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// kv_read and kv_search say the uses names that resolve to nothing after the used ones: `uses: [A] unknown: [billng]`;
// a note naming only those says `uses: [] unknown: [..]`.
func TestKVToolsSayTheUnknownUsesNames(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	srv := newServer(api.NewClient(sock), "test")
	ctx := context.Background()
	keyA := "aaaa111" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, keyA, "A"); err != nil {
		t.Fatal(err)
	}
	for p, set := range map[string]map[string]string{"A": {"rule/a": "quokka of A"}, "b": {"rule/b": "quokka of b", store.UsesKey: "A, billng"}} {
		if _, err := st.KVWrite(store.WithOwn(ctx, p), p, set, nil); err != nil { // each its writer's own project
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"kv_read", map[string]any{"project": "b", "prefixes": []any{"rule/"}}},
		{"kv_search", map[string]any{"project": "b", "query": "quokka", "mode": "fts"}},
	} {
		if text, isErr := callTool(t, srv, c.tool, c.args); isErr || !strings.HasPrefix(text, "uses: [A] unknown: [billng]\n") {
			t.Fatalf("%s: %v %s", c.tool, isErr, text)
		}
	}
	if _, err := st.KVWrite(ctx, "b", map[string]string{store.UsesKey: "billng"}, nil); err != nil {
		t.Fatal(err)
	}
	if text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "b", "prefixes": []any{"rule/"}}); isErr || !strings.HasPrefix(text, "uses: [] unknown: [billng]\n") {
		t.Fatalf("only an unknown name: %v %s", isErr, text)
	}
}
