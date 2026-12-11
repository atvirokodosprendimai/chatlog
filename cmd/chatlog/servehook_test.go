// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A forwarded failure is handled on the server's store, for the project the client named: the event row is the
// server's, the hook/on note the server holds counts it, though the event's cwd does not exist where the server runs.
func TestServeHookRunsTheHookOnTheServersStore(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	t.Cleanup(func() { st.Close() })
	if _, err := st.KVWrite(ctx, "p1", map[string]string{"hook/on/posttool/fail": "on", "hook/on/posttool/fail/tool": "Bash",
		"hook/on/posttool/fail/err": "yes", "hook/on/posttool/fail/action": "inc"}, nil); err != nil {
		t.Fatal(err)
	}
	input := `{"session_id":"s1","cwd":"/no/such/fleet/checkout","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"go test ./x"},"error":"Exit code 1"}`
	serveHook(ctx, dir, config.File{}, &search.Service{Store: st}, api.HookRequest{Event: "PostToolUseFailure", Input: json.RawMessage(input), Project: "p1"})
	h := sha256.Sum256([]byte("go test ./x"))
	key := "counter/hook/fail/s1/" + hex.EncodeToString(h[:])[:16]
	sum, err := st.KVSum(ctx, store.KVSumIn{Project: "p1", Paths: []string{key}})
	if err != nil || sum.Sums[key].Total != 1 {
		t.Fatalf("the server's note counted the failure in p1: %v %+v", err, sum)
	}
	evs, err := st.Events(ctx, "s1", 10)
	if err != nil || len(evs) == 0 || evs[0].Event != "PostToolUseFailure" {
		t.Fatalf("the event row is in the server's store: %v %+v", err, evs)
	}
	if b, err := os.ReadFile(hook.LogPath(dir)); err == nil {
		t.Fatalf("hook.Run failed on the server: %s", b)
	}
}
