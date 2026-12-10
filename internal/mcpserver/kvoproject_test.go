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

// kv_link through MCP carries o_project: from B, follow 1 shows the out-edge with A's label, follow 2 reaches A's note
// with its head and project, linked_to_project finds the subject; an edge without o_project has no such field.
func TestKVLinkToolCarriesOProject(t *testing.T) {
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
	for _, p := range []struct{ key, alias, note, head string }{
		{"526abcd0000000000000000000000000000000aa", "A", "rule/a", "RULE A"},
		{"526abce0000000000000000000000000000000bb", "B", "island/b", "ISLAND B"},
	} {
		if err := st.AddAlias(ctx, p.key, p.alias); err != nil {
			t.Fatal(err)
		}
		if _, err := st.KVWrite(ctx, p.alias, map[string]string{p.note: p.head}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if text, isErr := callTool(t, srv, "kv_link", map[string]any{"project": "B", "add": []any{
		map[string]any{"s": "island/b", "p": "applies_to", "o": "rule/a", "o_project": "A"},
		map[string]any{"s": "island/b", "p": "see_also", "o": "chat:7"},
	}}); isErr {
		t.Fatalf("kv_link: %s", text)
	}
	text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "B", "keys": []any{"island/b"}, "follow": 1})
	var got []store.KV
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || len(got) != 1 ||
		len(got[0].Out) != 2 || got[0].Out[0] != (store.Edge{P: "applies_to", O: "rule/a", OProject: "A"}) || got[0].Out[1] != (store.Edge{P: "see_also", O: "chat:7"}) {
		t.Fatalf("follow 1: %v %s", err, text)
	}
	if strings.Count(text, `"o_project"`) != 1 {
		t.Fatalf("an edge without o_project carries no o_project field: %s", text)
	}
	text, isErr = callTool(t, srv, "kv_read", map[string]any{"project": "B", "keys": []any{"island/b"}, "follow": 2})
	var walk api.KVReadWalk
	if err := json.Unmarshal([]byte(text), &walk); isErr || err != nil || len(walk.Reached) != 1 ||
		walk.Reached[0].Key != "rule/a" || walk.Reached[0].Project != "A" || walk.Reached[0].Head != "RULE A" {
		t.Fatalf("follow 2: %v %s", err, text)
	}
	text, isErr = callTool(t, srv, "kv_read", map[string]any{"project": "B", "linked_to": "rule/a", "linked_to_project": "A"})
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || len(got) != 1 || got[0].Key != "island/b" {
		t.Fatalf("linked_to rule/a in A: %v %s", err, text)
	}
}
