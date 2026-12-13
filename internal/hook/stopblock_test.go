// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"strings"
	"testing"
)

// A block note at stop through the real Stop entry (docs/hooks.md, "block at stop"), on a made-up transcript: the
// turn called a tracker tool and its last answer lacks the need/spec/how lines.
func TestABlockNoteRefusesTheStopOnceThroughTheHook(t *testing.T) {
	r := newRig(t)
	r.kv("hook/on/stop/intentfilter", "on", "hook/on/stop/intentfilter/tool", "mcp__.*tracker.*",
		"hook/on/stop/intentfilter/notanswer", `^\s*(need|spec|how):`, "hook/on/stop/intentfilter/action", "block intent missing: write need:, spec:, how:")
	ask := `{"type":"user","message":{"role":"user","content":"take issue 7"}}`
	call := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__tracker__issue_get","input":{"id":7}}]}}`
	result := `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"do it their way"}]}}`
	said := func(text string) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"text","text":%q}]}}`, text)
	}
	stop := func(tp, extra string) string {
		return r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q%s}`, tp, extra))
	}
	// r.transcript writes one file: each case writes its own lines right before its stop, never ahead of it
	plain := []string{ask, call, result, said("I fixed it.")}
	got := stop(r.transcript(plain...), "")
	if !strings.Contains(got, `"decision":"block"`) || !strings.Contains(got, `"reason":"chatlog hook/on/stop/intentfilter: intent missing: write need:, spec:, how:"`) {
		t.Fatalf("not the block Claude Code reads: %s", got)
	}
	for _, c := range []struct {
		name  string
		lines []string
		extra string
	}{
		{"stop_hook_active: never twice in a row", plain, `,"stop_hook_active":true`},
		{"the answer Claude Code sends has the lines", plain, `,"last_assistant_message":"Done.\nneed: a fix\nspec: in/out\nhow: a claim"`},
		{"the transcript's answer has the lines", []string{ask, call, result, said("need: a fix\nspec: x\nhow: y")}, ""},
		{"no tracker call in the turn", []string{ask, editLine, said("I fixed it.")}, ""},
		{"the tracker call was a subagent's, not the turn's", []string{ask,
			`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","id":"t9","name":"mcp__tracker__issue_get","input":{}}]}}`,
			said("I fixed it.")}, ""},
		{"the tracker call was before the person's last prompt", []string{ask, call, result, said("x"), userLine, editLine, said("I fixed it.")}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := stop(r.transcript(c.lines...), c.extra); got != "" {
				t.Fatalf("passes: %s", got)
			}
		})
	}
}

// A gate that blocks the stop gives the one reason; the note does not add a second.
func TestTheRecallGateWinsOverABlockNote(t *testing.T) {
	r := newRig(t)
	r.kv("hook/gate/recall", "on", "hook/on/stop/any", "on", "hook/on/stop/any/action", "block a note's reason")
	tp := r.transcript(`{"type":"user","message":{"role":"user","content":"why did it fail?"}}`, editLine)
	got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp))
	if !strings.Contains(got, `"reason":"chatlog gate recall:`) || strings.Contains(got, "a note's reason") {
		t.Fatalf("the gate's reason alone: %s", got)
	}
	r.kv("hook/gate/recall", "off")
	if got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp)); !strings.Contains(got, `"reason":"chatlog hook/on/stop/any: a note's reason"`) {
		t.Fatalf("no gate: the note blocks: %s", got)
	}
}
