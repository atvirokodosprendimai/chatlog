// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A forwarded event carries the client's entrypoint into the server's hook: a pretool deny note with entry=cli refuses
// the call of a "cli" session and lets the one of an "sdk-cli" session pass.
func TestServeHookEntryDenyByForwardedEntrypoint(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	t.Cleanup(func() { st.Close() })
	if _, err := st.KVWrite(store.WithOwn(ctx, "p1"), "p1", map[string]string{"hook/on/pretool/d": "on", "hook/on/pretool/d/tool": "Bash",
		"hook/on/pretool/d/action": "deny no way", "hook/on/pretool/d/lift": "never", "hook/on/pretool/d/entry": "cli"}, nil); err != nil {
		t.Fatal(err)
	}
	input := `{"session_id":"s1","cwd":"/no/such/fleet/checkout","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls x"}}`
	for _, c := range []struct {
		entrypoint string
		deny       bool
	}{{"cli", true}, {"sdk-cli", false}} {
		ans, err := serveHook(ctx, serveHookIn{Dir: dir, Svc: &search.Service{Store: st}}, api.HookRequest{Event: "PreToolUse",
			Input: json.RawMessage(input), Project: "p1", Entrypoint: c.entrypoint})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(ans.Out, `"permissionDecision":"deny"`) && strings.Contains(ans.Out, "no way"); got != c.deny {
			t.Fatalf("entrypoint %q: denied %v, want %v: %s", c.entrypoint, got, c.deny, ans.Out)
		}
	}
}
