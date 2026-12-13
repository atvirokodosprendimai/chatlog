// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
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

// the call agents made (prefixes, keys_only 1, limit, no context) answers the first keys with truncated and total, never a
// refusal; rerank without a context is still refused.
func TestKVReadToolLimitWithoutContextCaps(t *testing.T) {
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
	set := map[string]string{}
	for i := range 5 {
		set[fmt.Sprintf("now/k%d", i)] = "v"
	}
	set["task/open/1"] = "t"
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", set, nil); err != nil {
		t.Fatal(err)
	}
	text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "p", "prefixes": []any{"done/", "todo/", "task/", "now/"}, "keys_only": 1, "limit": 3})
	var page api.KVReadPage
	if err := json.Unmarshal([]byte(text), &page); isErr || err != nil || len(page.Keys) != 3 || page.Keys[0].Key != "now/k0" ||
		page.Keys[2].Key != "now/k2" || !page.Truncated || page.Total != 6 || page.Keys[0].Value != "" {
		t.Fatalf("limit 3: %v %v %s", isErr, err, text)
	}
	if text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "p", "prefixes": []any{"now/"}, "rerank": true}); !isErr ||
		!strings.Contains(text, "give context too") {
		t.Fatalf("rerank alone: %v %s", isErr, text)
	}
}
