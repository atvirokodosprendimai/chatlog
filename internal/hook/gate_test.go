// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// raw runs one event and returns the bytes Claude Code would read.
func (r *rig) raw(event, js string) string {
	r.t.Helper()
	var out bytes.Buffer
	if err := Run(context.Background(), event, strings.NewReader(js), &out, r.d); err != nil {
		r.t.Fatal(err)
	}
	return out.String()
}

func TestNoGateOnLeavesEveryAnswerAsItWas(t *testing.T) {
	r := newRig(t)
	tp := r.transcript(userLine, editLine)
	pre := fmt.Sprintf(`{"session_id":"s1","tool_name":"Edit","tool_use_id":"u","tool_input":{"file_path":"a"},"transcript_path":%q}`, tp)
	if got := r.raw("PreToolUse", pre); got != "" {
		t.Fatalf("no gate, no situation: PreToolUse says nothing, got %q", got)
	}
	if got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp)); got != "" {
		t.Fatalf("Stop says nothing: %q", got)
	}
	r.kv("hook/gate/act", "on")
	r.off("gate")
	if got := r.raw("PreToolUse", pre); got != "" {
		t.Fatalf("hooks.off gate turns every gate off: %q", got)
	}
}

func TestTheActGateRefusesInTheShapeClaudeCodeReads(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/act", "on")
	tp := r.transcript(userLine, editLine)
	got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Write","tool_use_id":"u","tool_input":{"file_path":"b"},"transcript_path":%q}`, tp))
	for _, w := range []string{`"hookEventName":"PreToolUse"`, `"permissionDecision":"deny"`, `"permissionDecisionReason":"chatlog gate act:`} {
		if !strings.Contains(got, w) {
			t.Fatalf("%s missing from %s", w, got)
		}
	}
	if r.count("PreToolUse") != 1 {
		t.Fatal("a refused call is still recorded")
	}
	recalled := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__chatlog__kv_search","input":{"query":"x"}}]}}`)
	if got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Write","tool_use_id":"u2","tool_input":{},"transcript_path":%q}`, recalled)); got != "" {
		t.Fatalf("after a recall the call passes: %q", got)
	}
}

func TestASubagentIsJudgedByItsOwnTurn(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/act", "on")
	main := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__chatlog__kv_search","input":{}}]}}`)
	sub := filepath.Join(strings.TrimSuffix(main, ".jsonl"), "subagents")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	brief := `{"type":"user","isSidechain":true,"message":{"role":"user","content":"do the task"}}`
	if err := os.WriteFile(filepath.Join(sub, "agent-a1.jsonl"), []byte(brief+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	call := func(id string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","agent_id":%q,"tool_name":"Edit","tool_use_id":"u-%s","tool_input":{},"transcript_path":%q}`, id, id, main))
	}
	if got := call("a1"); !strings.Contains(got, "deny") {
		t.Fatalf("main's recall is not the subagent's: %q", got)
	}
	if got := call("a2"); strings.Contains(got, "deny") {
		t.Fatalf("a subagent whose transcript is not there is not judged by main's: %q", got)
	}
	if got := call("../../x"); strings.Contains(got, "deny") {
		t.Fatalf("an id that is not a plain name names no file: %q", got)
	}
}

func TestTheRecallGateBlocksTheStopOnce(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/recall", "on")
	tp := r.transcript(`{"type":"user","message":{"role":"user","content":"why did it fail?"}}`, editLine)
	got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp))
	if !strings.Contains(got, `"decision":"block"`) || !strings.Contains(got, `"reason":"chatlog gate recall:`) {
		t.Fatalf("block shape: %s", got)
	}
	if got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q,"stop_hook_active":true}`, tp)); got != "" {
		t.Fatalf("once: %s", got)
	}
}

func TestTheWakeGateReadsTheOwedWakeAndTheContext(t *testing.T) {
	r := wakeRig(t)
	r.kvIn("global", map[string]string{"hook/gate/wake": "on"})
	r.start("/u/a", "compact")
	small := r.transcript(userLine, `{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":2,"cache_read_input_tokens":9000,"cache_creation_input_tokens":0}}}`)
	edit := func(tp string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","cwd":"/u/a","tool_name":"Edit","tool_use_id":"u","tool_input":{},"transcript_path":%q}`, tp))
	}
	if got := edit(small); !strings.Contains(got, "WAKE NOT DONE") || !strings.Contains(got, "deny") {
		t.Fatalf("owed, 4%% used: refused: %s", got)
	}
	big := r.transcript(userLine, editLine) // 130k of 200k
	if got := edit(big); strings.Contains(got, "deny") {
		t.Fatalf("a context that already holds a load passes: %s", got)
	}
	r.done("path:/u/a", "LOADED files=1/1")
	if got := edit(small); strings.Contains(got, "deny") {
		t.Fatalf("done: passes: %s", got)
	}
}

func TestABadGateNoteIsNamedAtThePrompt(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/look", "on", "hook/gate/look/n", "many")
	got, err := r.prompt("s1", "hello there friend", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "kv rules NOT read") || !strings.Contains(got, "hook/gate/look/n") {
		t.Fatalf("bad gate note named: %q", got)
	}
}
