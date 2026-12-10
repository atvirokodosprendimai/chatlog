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

// Projects named by path through the store's own root cache (store/projectpath_words.md): chatlog, deployments and
// teisoraos side by side under /ws. kv_read of chatlog that uses "deployments, teisoraos" starts `uses: [deployments,
// teisoraos]` and marks their rows so; kv_link o_project deployments/etar_lt reads back by that path.
func TestKVToolsNameProjectsByPath(t *testing.T) {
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
	keyC, keyD, keyT := "c0c0c0c"+strings.Repeat("1", 33), "d0d0d0d"+strings.Repeat("2", 33), "e0e0e0e"+strings.Repeat("3", 33)
	if err := st.AddAlias(ctx, keyC, "chatlog"); err != nil {
		t.Fatal(err)
	}
	for root, key := range map[string]string{"/ws/chatlog": keyC, "/ws/deployments": keyD, "/ws/teisoraos": keyT} {
		st.PutRootKey(root, key)
	}
	for key, set := range map[string]map[string]string{keyC: {"rule/c": "C", "island/x": "X", store.UsesKey: "deployments, teisoraos"},
		keyD: {"rule/d": "D"}, keyT: {"rule/t": "T"}} {
		if _, err := st.KVWrite(ctx, key, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "chatlog", "prefixes": []any{"rule/"}})
	head, body, _ := strings.Cut(text, "\n")
	if isErr || head != "uses: [deployments, teisoraos]" || !strings.Contains(body, `"project":"deployments"`) || !strings.Contains(body, `"project":"teisoraos"`) {
		t.Fatalf("kv_read with uses by path: %v %s", isErr, text)
	}
	if text, isErr := callTool(t, srv, "kv_link", map[string]any{"project": "chatlog", "add": []any{
		map[string]any{"s": "island/x", "p": "applies_to", "o": "rule/d", "o_project": "deployments/etar_lt"}}}); isErr {
		t.Fatalf("kv_link: %s", text)
	}
	text, isErr = callTool(t, srv, "kv_read", map[string]any{"project": "chatlog", "keys": []any{"island/x"}, "follow": 1})
	var got []store.KV
	if h, b, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(h, "uses: ") {
		text = b // the read names the used projects first
	}
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || len(got) != 1 || len(got[0].Out) != 1 || got[0].Out[0].OProject != "deployments/etar_lt" {
		t.Fatalf("follow 1: %v %s", err, text)
	}
}
