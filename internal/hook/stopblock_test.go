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
	if !strings.Contains(got, `"decision":"block"`) || !strings.Contains(got, `"reason":"chatlog hook/on/stop/intentfilter: intent missing: write need:, spec:, how:`+x1()+`"`) {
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
	if got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp)); !strings.Contains(got, `"reason":"chatlog hook/on/stop/any: a note's reason`+x1()+`"`) {
		t.Fatalf("no gate: the note blocks: %s", got)
	}
}

// The turn's calls come from this hook's own rows (the session's tool rows since its last UserPromptSubmit row), so a
// transcript that is missing, empty or behind the hook can neither hide this turn's call nor lend an older turn's
// (the adversary's A1, A2, A3 and the turn-2 lag on 76a8ca8c). Every name below is made up.
func TestStopReadsTheTurnsCallsFromTheStoreNotOnlyTheTranscript(t *testing.T) {
	note := []string{"hook/on/stop/intentfilter", "on", "hook/on/stop/intentfilter/tool", "mcp__tracker__.*",
		"hook/on/stop/intentfilter/notanswer", `^\s*(need|spec|how):`, "hook/on/stop/intentfilter/action", "block intent missing"}
	ask := `{"type":"user","message":{"role":"user","content":"take issue 7"}}`
	call := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__tracker__issue_get","input":{"id":7}}]}}`
	answer := `{"type":"assistant","message":{"content":[{"type":"text","text":"I fixed it."}]}}`
	blocked := `"reason":"chatlog hook/on/stop/intentfilter: intent missing` + x1() + `"`
	for _, c := range []struct {
		name  string
		lines []string // the transcript as the Stop hook finds it; nil: no file at all
		turn2 bool     // a second prompt (with an Edit) came after the tracker turn
		block bool
	}{
		{"A1 no transcript file: this turn's tracker call still counts", nil, false, true},
		{"A3 an empty transcript: the call still counts", []string{}, false, true},
		{"A2 a transcript behind the hook (the prompt only): the call still counts", []string{ask}, false, true},
		{"turn-2 lag: the transcript holds turn 1's call, not turn 2's prompt: turn 1's call does not count", []string{ask, call, answer}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.kv(note...)
			tp := r.dir + "/none.jsonl"
			if c.lines != nil {
				tp = r.transcript(c.lines...)
			}
			hook := func(event, js string) { r.raw(event, js) } // a missing transcript is logged by the hook, never fatal
			hook("UserPromptSubmit", fmt.Sprintf(`{"session_id":"s1","prompt":"take issue 7","transcript_path":%q}`, tp))
			hook("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"mcp__tracker__issue_get","tool_use_id":"t1","tool_input":{"id":7},"transcript_path":%q}`, tp))
			hook("PostToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"mcp__tracker__issue_get","tool_use_id":"t1","tool_input":{"id":7},"tool_response":"x","transcript_path":%q}`, tp))
			if c.turn2 {
				hook("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q,"last_assistant_message":"I fixed it."}`, tp))                         // a real turn ends with a Stop
				hook("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q,"last_assistant_message":"I fixed it.","stop_hook_active":true}`, tp)) // that stop was blocked: the model's next stop passes and ends the turn
				hook("UserPromptSubmit", fmt.Sprintf(`{"session_id":"s1","prompt":"thanks, now rename the file","transcript_path":%q}`, tp))
				hook("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Edit","tool_use_id":"t2","tool_input":{"file_path":"a"},"transcript_path":%q}`, tp))
				hook("PostToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Edit","tool_use_id":"t2","tool_input":{"file_path":"a"},"tool_response":"ok","transcript_path":%q}`, tp))
			}
			got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q,"last_assistant_message":"I fixed it."}`, tp))
			if c.block != strings.Contains(got, blocked) {
				t.Fatalf("want block %v, got %s", c.block, got)
			}
		})
	}
}
