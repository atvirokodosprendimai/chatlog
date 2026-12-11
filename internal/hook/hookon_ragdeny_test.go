// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A pretool rag with deny yes on a temp store, by words only (no embedder, so the scores are WordScore): a Bash call
// whose description matches a tool key is refused with the key and its head; the refusal lifts after a kv_read of the
// key in the turn; a call that matches no key passes with no deny row.
func TestAPretoolRagRefusesACallAToolDoes(t *testing.T) {
	const head = "chatlog q push|claim|done PREFIX: a kv prefix as a queue"
	pre := func(r *rig, cmd, description string, lines ...string) string {
		js := fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"t9","tool_input":{"command":%q,"description":%q},"transcript_path":%q}`,
			cmd, description, r.transcript(lines...))
		return r.raw("PreToolUse", js)
	}
	setup := func(t *testing.T) *rig {
		r := newRig(t)
		r.off("ingest")
		// the query "push an item to a kv queue python -c import json" holds 4 of its 11 terms in the key and head: 0.36, over 0.25
		r.kv("hook/on/pretool/toolrag", "on", "hook/on/pretool/toolrag/tool", "Bash", "hook/on/pretool/toolrag/deny", "yes",
			"hook/on/pretool/toolrag/minscore", "0.25", "hook/on/pretool/toolrag/action", "rag tool/", "tool/kvq-cli", head)
		return r
	}
	cmd := "python3 -c 'import json'"
	kvRead := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"r2","name":"mcp__chatlog__kv_read","input":{"keys":["tool/kvq-cli"]}}]}}`

	r := setup(t)
	got := pre(r, cmd, "push an item to a kv queue", userLine)
	if !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, "chatlog hook/on/pretool/toolrag: a tool for this exists: tool/kvq-cli: "+head+": use it") {
		t.Fatalf("refused, naming the key and its head: %s", got)
	}
	if rows, want := r.hookOnRows(), []string{"pretool/toolrag | deny key=" + sha16(cmd) + " count=0 found=1"}; !slices.Equal(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
	if got := pre(r, cmd, "push an item to a kv queue", userLine, bashCall("t1", cmd), kvRead); strings.Contains(got, "deny") || strings.Contains(got, "tool/kvq-cli") {
		t.Fatalf("after a kv_read of the key: passes, silent: %s", got)
	}

	r = setup(t)
	if got := pre(r, "ls build", "list the files of a dir", userLine); strings.Contains(got, "deny") {
		t.Fatalf("no key matches: passes: %s", got)
	}
	if rows, want := r.hookOnRows(), []string{"pretool/toolrag | rag key=" + sha16("ls build") + " count=0 found=0"}; !slices.Equal(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
}
