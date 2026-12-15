// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The one turn reader (know.TurnFrom, internal/know/domain/turnsrc_words.md) through the real hook entries: the four
// edges of the stop note's turn, a session with no id, and the deny notes and gates with no transcript (opencode sends
// no transcript_path). Every name below is made up; each case builds its own rig and writes its transcript right
// before its event (r.transcript writes one file).

// tsNote is a stop note that blocks a turn that called a tracker tool and whose answer lacks the need/spec/how lines.
var tsNote = []string{"hook/on/stop/intentfilter", "on", "hook/on/stop/intentfilter/tool", "mcp__tracker__.*",
	"hook/on/stop/intentfilter/notanswer", `^\s*(need|spec|how):`, "hook/on/stop/intentfilter/action", "block intent missing"}

const (
	tsAsk    = `{"type":"user","message":{"role":"user","content":"take issue 7"}}`
	tsAsk2   = `{"type":"user","message":{"role":"user","content":"thanks, now rename the file"}}`
	tsCall   = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"mcp__tracker__issue_get","input":{"id":7}}]}}`
	tsResult = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x"}]}}`
	tsSaid   = `{"type":"assistant","message":{"content":[{"type":"text","text":"I fixed it."}]}}`
)

// tsHook sends one event of a session as the harness would: transcript is its path ("" none).
func (r *rig) tsHook(event, session, transcript, fields string) string {
	r.t.Helper()
	if fields != "" {
		fields = "," + fields
	}
	return r.raw(event, fmt.Sprintf(`{"session_id":%q,"transcript_path":%q%s}`, session, transcript, fields))
}

// tsPrompt, tsTool and tsStop are the rows a turn leaves: a prompt, a tool call (Pre and Post) and a stop.
func (r *rig) tsPrompt(session, transcript, text string) {
	r.t.Helper()
	r.tsHook("UserPromptSubmit", session, transcript, fmt.Sprintf(`"prompt":%q`, text))
}

func (r *rig) tsTool(session, transcript, tool, id, input string) {
	r.t.Helper()
	f := fmt.Sprintf(`"tool_name":%q,"tool_use_id":%q,"tool_input":%s`, tool, id, input)
	r.tsHook("PreToolUse", session, transcript, f)
	r.tsHook("PostToolUse", session, transcript, f+`,"tool_response":"ok"`)
}

func (r *rig) tsStop(session, transcript string) string {
	r.t.Helper()
	return r.tsHook("Stop", session, transcript, `"last_assistant_message":"I fixed it."`)
}

func TestStopNoteReadsOneTurnFromTheRowsInItsFourEdges(t *testing.T) {
	blocked := func(got string) bool {
		return strings.Contains(got, `"decision":"block"`) && strings.Contains(got, "intent missing")
	}
	t.Run("F2a no prompt row at all: the tracker rows and a transcript behind the hook still block", func(t *testing.T) {
		r := newRig(t)
		r.kv(tsNote...)
		r.tsTool("s1", "", "mcp__tracker__issue_get", "t1", `{"id":7}`)
		if got := r.tsStop("s1", r.transcript(tsAsk)); !blocked(got) {
			t.Fatalf("want block, got %q", got)
		}
	})
	t.Run("F2b a prompt row only of another session: this session's tracker rows still block", func(t *testing.T) {
		r := newRig(t)
		r.kv(tsNote...)
		r.tsPrompt("s2", "", "take issue 7")
		r.tsTool("s1", "", "mcp__tracker__issue_get", "t1", `{"id":7}`)
		if got := r.tsStop("s1", r.transcript(tsAsk)); !blocked(got) {
			t.Fatalf("want block, got %q", got)
		}
	})
	t.Run("F3 a queued second prompt mid-turn does not drop the calls before it", func(t *testing.T) {
		r := newRig(t)
		r.kv(tsNote...)
		r.tsPrompt("s1", "", "take issue 7")
		r.tsTool("s1", "", "mcp__tracker__issue_get", "t1", `{"id":7}`)
		r.tsPrompt("s1", "", "thanks, now rename the file")
		if got := r.tsStop("s1", r.transcript(tsAsk, tsCall, tsResult, tsAsk2, tsSaid)); !blocked(got) {
			t.Fatalf("want block, got %q", got)
		}
	})
	t.Run("F4 turn 2's prompt row never written: turn 1's call, ended by its Stop, does not count", func(t *testing.T) {
		r := newRig(t)
		r.kv(tsNote...)
		r.tsPrompt("s1", "", "take issue 7")
		r.tsTool("s1", "", "mcp__tracker__issue_get", "t1", `{"id":7}`)
		r.tsHook("Stop", "s1", r.transcript(tsAsk, tsCall, tsResult, tsSaid), `"last_assistant_message":"need: a fix\nspec: x\nhow: y"`)
		r.tsTool("s1", "", "Edit", "t2", `{"file_path":"a"}`)
		if got := r.tsStop("s1", r.transcript(tsAsk, tsCall, tsResult, tsSaid)); got != "" {
			t.Fatalf("want a pass, got %q", got)
		}
	})
	t.Run("F9 no session id and no transcript: nothing can say what the turn did, the note acts", func(t *testing.T) {
		r := newRig(t)
		r.kv(tsNote...)
		if got := r.tsStop("", ""); !strings.Contains(got, `"decision":"block"`) {
			t.Fatalf("want block, got %q", got)
		}
	})
	t.Run("F1 a say note's tool still sees the turn's call after a block note refused the first stop", func(t *testing.T) {
		r := newRig(t)
		r.kv(tsNote...)
		r.kv("hook/on/stop/seen", "on", "hook/on/stop/seen/tool", "mcp__tracker__.*", "hook/on/stop/seen/action", "say tracker call seen")
		r.tsPrompt("s1", "", "take issue 7")
		r.tsTool("s1", "", "mcp__tracker__issue_get", "t1", `{"id":7}`)
		if got := r.tsStop("s1", r.transcript(tsAsk, tsCall, tsResult, tsSaid)); !blocked(got) {
			t.Fatalf("the first stop is blocked by the block note, got %q", got)
		}
		r.tsTool("s1", "", "Edit", "t2", `{"file_path":"a"}`)
		second := r.tsHook("Stop", "s1", r.transcript(tsAsk, tsCall, tsResult, tsSaid), `"stop_hook_active":true,"last_assistant_message":"I fixed it."`)
		if !strings.Contains(second, "tracker call seen") {
			t.Fatalf("the blocked stop ended no turn: the tracker call is still in it and the say note says, got %q", second)
		}
		var stops []store.Event
		for _, e := range r.events() {
			if e.Event == "Stop" {
				stops = append(stops, e)
			}
		}
		sort.Slice(stops, func(i, j int) bool { return stops[i].ID < stops[j].ID })
		if len(stops) != 2 || stops[0].Output != "[stop blocked]" || stops[1].Output != "" {
			t.Fatalf("the blocked stop's row is marked, the unblocked one's is not: %+v", stops)
		}
	})
}

// opencode sends no transcript_path: the turn then comes from the session's rows (docs/hooks.md).
func TestDenyNotesAndGatesReadTheTurnFromRowsWithNoTranscript(t *testing.T) {
	recall := func(r *rig) {
		r.tsTool("s1", "", "mcp__chatlog__kv_search", "r1", `{"query":"x"}`)
	}
	t.Run("opencode deny note: refused before a recall, passes after one in the same turn", func(t *testing.T) {
		r := newRig(t)
		r.kv("hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/action", "deny not {key}")
		r.tsPrompt("s1", "", "run the thing")
		pre := func(id string) string {
			return r.tsHook("PreToolUse", "s1", "", fmt.Sprintf(`"tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":"make thing"}`, id))
		}
		if got := pre("u1"); !strings.Contains(got, `"permissionDecision":"deny"`) {
			t.Fatalf("no recall in the turn: refused, got %q", got)
		}
		recall(r)
		if got := pre("u2"); strings.Contains(got, "deny") {
			t.Fatalf("after a recall row: passes, got %q", got)
		}
	})
	t.Run("opencode gate: an Edit is refused before a recall", func(t *testing.T) {
		r := newRig(t)
		r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off")
		r.tsPrompt("s1", "", "rename the file")
		pre := func(id string) string {
			return r.tsHook("PreToolUse", "s1", "", fmt.Sprintf(`"tool_name":"Edit","tool_use_id":%q,"tool_input":{"file_path":"a"}`, id))
		}
		if got := pre("u1"); !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, "chatlog gate act:") {
			t.Fatalf("no recall in the turn: refused, got %q", got)
		}
		recall(r)
		if got := pre("u2"); strings.Contains(got, "deny") {
			t.Fatalf("after a recall row: passes, got %q", got)
		}
	})
}

// The store turn wins over a transcript that lags the hook: a typed prompt row of this turn is there, the transcript
// still holds the previous turn and its recall (the order check), so a gate or a deny note must not pass on it.
func TestGatesAndDenyNotesTakeThisTurnsRowsOverATranscriptBehind(t *testing.T) {
	const (
		tsSearchCall   = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"r0","name":"mcp__chatlog__kv_search","input":{"query":"x"}}]}}`
		tsSearchResult = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"r0","content":"none"}]}}`
		tsRename       = `{"type":"user","message":{"role":"user","content":"rename the file"}}`
	)
	edit := func(r *rig, transcript string) string {
		return r.tsHook("PreToolUse", "s1", transcript, `"tool_name":"Edit","tool_use_id":"u1","tool_input":{"file_path":"a"}`)
	}
	t.Run("order check: act gate, a transcript behind with the previous turn's recall does not let this turn's Edit through", func(t *testing.T) {
		r := newRig(t)
		r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off")
		r.tsPrompt("s1", "", "rename the file")
		got := edit(r, r.transcript(tsAsk, tsSearchCall, tsSearchResult, tsSaid))
		if !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, "chatlog gate act:") {
			t.Fatalf("this turn has no recall: refused, got %q", got)
		}
	})
	t.Run("order check: deny note, a transcript behind with the previous turn's recall does not let this turn's Bash through", func(t *testing.T) {
		r := newRig(t)
		r.kv("hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/action", "deny not {key}")
		r.tsPrompt("s1", "", "run the thing")
		got := r.tsHook("PreToolUse", "s1", r.transcript(tsAsk, tsSearchCall, tsSearchResult, tsSaid),
			`"tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"make thing"}`)
		if !strings.Contains(got, `"permissionDecision":"deny"`) {
			t.Fatalf("this turn has no recall: refused, got %q", got)
		}
	})
	t.Run("control: a transcript at this turn and the recall rows written: the Edit passes", func(t *testing.T) {
		r := newRig(t)
		r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off")
		r.tsPrompt("s1", "", "rename the file")
		r.tsTool("s1", "", "mcp__chatlog__kv_search", "r1", `{"query":"x"}`)
		if got := edit(r, r.transcript(tsRename, tsSearchCall, tsSearchResult)); strings.Contains(got, "deny") {
			t.Fatalf("recall in this turn: passes, got %q", got)
		}
	})
	t.Run("control: a transcript at this turn and the recall rows written: the deny note's Bash passes", func(t *testing.T) {
		r := newRig(t)
		r.kv("hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/action", "deny not {key}")
		r.tsPrompt("s1", "", "run the thing")
		r.tsTool("s1", "", "mcp__chatlog__kv_search", "r1", `{"query":"x"}`)
		tsRun := `{"type":"user","message":{"role":"user","content":"run the thing"}}`
		got := r.tsHook("PreToolUse", "s1", r.transcript(tsRun, tsSearchCall, tsSearchResult),
			`"tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"make thing"}`)
		if strings.Contains(got, "deny") {
			t.Fatalf("recall in this turn: passes, got %q", got)
		}
	})
}
