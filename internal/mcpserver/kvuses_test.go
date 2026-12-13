// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"context"
	"encoding/json"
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

// kv_read and kv_search of a project that uses another start with the line `uses: [A]`, then the JSON as before; a page
// carries the field uses; a project with no uses note answers the bare JSON, byte for byte as before.
func TestKVReadAndSearchToolsNameTheUsedProjects(t *testing.T) {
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
	for p, set := range map[string]map[string]string{"A": {"rule/a": "quokka of A"}, "b": {"rule/b": "quokka of b"}, "c": {"rule/c": "quokka of c"}} {
		if _, err := st.KVWrite(store.WithOwn(ctx, p), p, set, nil); err != nil { // each its writer's own project
			t.Fatal(err)
		}
	}
	// no uses note: the bare JSON
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"kv_read", map[string]any{"project": "b", "prefixes": []any{"rule/"}}},
		{"kv_search", map[string]any{"project": "b", "query": "quokka", "mode": "fts"}},
	} {
		if text, isErr := callTool(t, srv, c.tool, c.args); isErr || !strings.HasPrefix(text, "[") || strings.Contains(text, "uses") || strings.Contains(text, "rule/a") {
			t.Fatalf("%s with no uses note: %v %s", c.tool, isErr, text)
		}
	}
	if _, err := st.KVWrite(ctx, "b", map[string]string{store.UsesKey: "A"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"kv_read", map[string]any{"project": "b", "prefixes": []any{"rule/"}}},
		{"kv_search", map[string]any{"project": "b", "query": "quokka", "mode": "fts"}},
	} {
		text, isErr := callTool(t, srv, c.tool, c.args)
		head, body, _ := strings.Cut(text, "\n")
		var rows []store.KV
		if isErr || head != "uses: [A]" || json.Unmarshal([]byte(body), &rows) != nil || len(rows) != 2 || !strings.Contains(body, `"project":"A"`) {
			t.Fatalf("%s with b uses A: %v %s", c.tool, isErr, text)
		}
	}
	text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "b", "prefixes": []any{"rule/"}, "limit": 5})
	var page api.KVReadPage
	if err := json.Unmarshal([]byte(text), &page); isErr || err != nil || len(page.Uses) != 1 || page.Uses[0] != "A" || page.Total != 2 {
		t.Fatalf("a page carries uses: %v %v %s", isErr, err, text)
	}
	if text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "b", "prefixes": []any{"global/"}}); isErr || !strings.HasPrefix(text, "[") {
		t.Fatalf("a global/ read reads no uses: %v %s", isErr, text)
	}
}
