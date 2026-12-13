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
	"github.com/mark3labs/mcp-go/server"
)

// callTool sends one tools/call through the MCP server as a client would and returns the result's text, and whether the
// tool answered an error.
func callTool(t *testing.T, srv *server.MCPServer, name string, args map[string]any) (string, bool) {
	t.Helper()
	msg, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(srv.HandleMessage(context.Background(), msg))
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil || len(resp.Result.Content) == 0 {
		t.Fatalf("%s: %s %v", name, b, err)
	}
	return resp.Result.Content[0].Text, resp.Result.IsError
}

// kv_link through MCP keeps by when the client sends it, and leaves it out (old client) without a trace in the answer;
// a by outside m, me, src is the tool's error and writes nothing.
func TestKVLinkToolCarriesByBothWays(t *testing.T) {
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
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", map[string]string{"rule/a": "A", "rule/b": "B"}, nil); err != nil {
		t.Fatal(err)
	}
	if text, isErr := callTool(t, srv, "kv_link", map[string]any{"project": "p", "add": []any{
		map[string]any{"s": "rule/a", "p": "decided_by", "o": "chat:7", "by": "owner"},
		map[string]any{"s": "rule/a", "p": "see_also", "o": "rule/b"},
	}}); isErr {
		t.Fatalf("kv_link: %s", text)
	}
	if text, isErr := callTool(t, srv, "kv_link", map[string]any{"project": "p", "add": []any{
		map[string]any{"s": "rule/b", "p": "see_also", "o": "rule/a", "by": "boss"}}}); !isErr || !strings.Contains(text, `by "boss" is not one of`) {
		t.Fatalf("a by outside owner, me, src: %s %v", text, isErr)
	}
	text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "p", "keys": []any{"rule/a", "rule/b"}, "follow": 1})
	if isErr {
		t.Fatal(text)
	}
	var got []store.KV
	if err := json.Unmarshal([]byte(text), &got); err != nil || len(got) != 2 {
		t.Fatalf("%s %v", text, err)
	}
	if len(got[0].Out) != 2 || got[0].Out[0] != (store.Edge{P: "decided_by", O: "chat:7", By: "owner"}) || got[0].Out[1] != (store.Edge{P: "see_also", O: "rule/b"}) {
		t.Fatalf("rule/a out: %+v", got[0].Out)
	}
	if len(got[1].In) != 1 || got[1].In[0] != (store.Edge{S: "rule/a", P: "see_also"}) || len(got[1].Out) != 0 {
		t.Fatalf("rule/b, the refused edge never written: %+v %+v", got[1].In, got[1].Out)
	}
	if strings.Count(text, `"by"`) != 1 {
		t.Fatalf("an edge with no by carries no by field: %s", text)
	}
	// a walk (follow 2+) carries by on the via that reached each key, and none where the edge has none
	if _, err := st.KVWrite(context.Background(), "p", map[string]string{"rule/c": "C"}, nil); err != nil {
		t.Fatal(err)
	}
	if text, isErr := callTool(t, srv, "kv_link", map[string]any{"project": "p", "add": []any{map[string]any{"s": "rule/c", "p": "affects", "o": "rule/a", "by": "me"}}}); isErr {
		t.Fatal(text)
	}
	text, isErr = callTool(t, srv, "kv_read", map[string]any{"project": "p", "keys": []any{"rule/b"}, "follow": 3})
	var walk api.KVReadWalk
	if err := json.Unmarshal([]byte(text), &walk); isErr || err != nil || len(walk.Reached) != 2 ||
		walk.Reached[0].Via != (store.Via{S: "rule/a", P: "see_also", O: "rule/b"}) || walk.Reached[1].Via != (store.Via{S: "rule/c", P: "affects", O: "rule/a", By: "me"}) {
		t.Fatalf("walk: %v %s", err, text)
	}
}
