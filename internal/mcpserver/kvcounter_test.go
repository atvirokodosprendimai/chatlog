// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// kv_write inc and dec, kv_read sums (docs/kv-counter.md): through the tool as a client calls it; a wrong type is refused.
func TestKVWriteToolIncDecAndKVReadToolSums(t *testing.T) {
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
	srv := newServerFor(api.NewClient(sock), "test", project.ID{Key: "p", Name: "p"}) // p: the server's own project, new to the store
	text, isErr := callTool(t, srv, "kv_write", map[string]any{"project": "p", "inc": map[string]any{"c/s1/a": 2, "c/s1/b": "3"}, "dec": map[string]any{"c/s2/a": 1}})
	if isErr || !strings.Contains(text, `"counters":{"c/s1/a":2,"c/s1/b":3,"c/s2/a":-1}`) {
		t.Fatalf("inc and dec: %v %s", isErr, text)
	}
	for name, args := range map[string]map[string]any{
		"inc a string":        {"inc": "c/a"},
		"inc of a bool":       {"inc": map[string]any{"c/a": true}},
		"inc not whole":       {"inc": map[string]any{"c/a": 2.5}},
		"dec of a word":       {"dec": map[string]any{"c/a": "abc"}},
		"inc over the bound":  {"inc": map[string]any{"c/a": 1e10}},
		"one key in both":     {"inc": map[string]any{"c/a": 1}, "dec": map[string]any{"c/a": 1}},
		"a misspelt argument": {"incr": map[string]any{"c/a": 1}},
	} {
		args["project"] = "p"
		if text, isErr := callTool(t, srv, "kv_write", args); !isErr {
			t.Errorf("%s: accepted: %s", name, text)
		}
	}
	text, isErr = callTool(t, srv, "kv_read", map[string]any{"project": "p", "prefixes": []any{"c/"}, "sums": 1})
	var s api.KVReadSums
	if err := json.Unmarshal([]byte(text), &s); isErr || err != nil || len(s.Keys) != 3 || s.Sums["c/"].Total != 4 || s.Sums["c/"].Levels["c/s1/"] != 5 {
		t.Fatalf("sums 1: %v %v %s", isErr, err, text)
	}
	if text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "p", "prefixes": []any{"c/"}}); isErr || !strings.HasPrefix(text, "[") {
		t.Fatalf("without sums, the plain array: %s", text)
	}
	if text, isErr := callTool(t, srv, "kv_read", map[string]any{"project": "p", "prefixes": []any{"c/"}, "follow": 2, "sums": 1}); isErr || !strings.Contains(text, `"sums":{"c/":{"total":4`) {
		t.Fatalf("sums with follow 2: %s", text)
	}
}
