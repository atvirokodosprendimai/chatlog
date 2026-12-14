// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"iter"
	"reflect"
	"strings"
	"testing"
)

// backwards hands the lines last first, as the shell reads a file from its end.
func backwards(lines ...string) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for i := len(lines) - 1; i >= 0; i-- {
			if !yield([]byte(lines[i])) {
				return
			}
		}
	}
}

// injectedBy is a made-up answer to "did the harness put this in the person's role": a non-human origin, a scheduled
// task, or a text opening with one of the machine prefixes.
func injectedBy(in InjectedIn) bool {
	if in.HasOrigin && in.Origin != "human" || in.Scheduled {
		return true
	}
	for _, p := range in.Machine {
		if strings.HasPrefix(in.Text, p) {
			return true
		}
	}
	return false
}

const (
	oldPrompt = `{"type":"user","message":{"role":"user","content":"an older prompt"}}`
	oldTool   = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{}}]}}`
	prompt    = `{"type":"user","message":{"role":"user","content":"fix the build"}}`
	call1     = `{"type":"assistant","message":{"content":[{"type":"text","text":"on it"},{"type":"tool_use","id":"u1","name":"Bash","input":{"command":"ls"}}],"usage":{"input_tokens":3,"cache_read_input_tokens":100,"cache_creation_input_tokens":10}}}`
	result    = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"a"}]}}`
	call2     = `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"a"}},{"type":"tool_use","name":"Read","input":{}}],"usage":{"input_tokens":1,"cache_read_input_tokens":200,"cache_creation_input_tokens":5}}}`
	side      = `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","name":"Grep","input":{}}],"usage":{"input_tokens":9000}}}`
	meta      = `{"type":"user","isMeta":true,"message":{"content":"Stop hook feedback: x"}}`
	said      = `{"type":"assistant","message":{"content":[{"type":"text","text":"done"}]}}`
	saidMore  = `{"type":"assistant","message":{"content":[{"type":"text","text":"and more"}]}}`
	notif     = `{"type":"user","origin":{"kind":"task-notification"},"message":{"role":"user","content":"<task-notification>build finished</task-notification>"}}`
	machine   = `{"type":"user","message":{"role":"user","content":"Made-up harness: the job ended"}}`
)

func TestTurnOf(t *testing.T) {
	bashUse := Use{Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`), ID: "u1"}
	editUse := Use{Name: "Edit", Input: json.RawMessage(`{"file_path":"a"}`)}
	readUse := Use{Name: "Read", Input: json.RawMessage(`{}`)}
	for _, c := range []struct {
		name string
		in   TurnOfIn
		want TurnOut
	}{
		{"everything after the last typed prompt, in order; the older turn, the subagent, meta and junk left out",
			TurnOfIn{Lines: backwards(oldPrompt, oldTool, prompt, call1, result, side, meta, call2, `not json`, `{"type":"summary"}`), Injected: injectedBy},
			TurnOut{Turn: Turn{"fix the build", []Use{bashUse, editUse, readUse}}, OK: true}},
		{"the answer is the text after the last call", TurnOfIn{Lines: backwards(prompt, call1, said), Injected: injectedBy},
			TurnOut{Turn: Turn{"fix the build", []Use{bashUse}}, OK: true, Answer: "done"}},
		{"two answer texts are joined in order", TurnOfIn{Lines: backwards(prompt, call1, said, saidMore), Injected: injectedBy},
			TurnOut{Turn: Turn{"fix the build", []Use{bashUse}}, OK: true, Answer: "done\nand more"}},
		{"a prompt given as text blocks",
			TurnOfIn{Lines: backwards(`{"type":"user","message":{"content":[{"type":"text","text":"hello"},{"type":"image"},{"type":"text","text":"there"}]}}`, call2), Injected: injectedBy},
			TurnOut{Turn: Turn{"hello\nthere", []Use{editUse, readUse}}, OK: true}},
		{"no typed prompt in the lines", TurnOfIn{Lines: backwards(call1, result), Injected: injectedBy}, TurnOut{}},
		{"no lines", TurnOfIn{Lines: backwards(), Injected: injectedBy}, TurnOut{}},
		{"a prompt alone is a turn with no calls", TurnOfIn{Lines: backwards(prompt), Injected: injectedBy}, TurnOut{Turn: Turn{Prompt: "fix the build"}, OK: true}},
		{"a task notification is not a prompt: the turn reaches back to what was typed", TurnOfIn{Lines: backwards(prompt, call2, notif, call1), Injected: injectedBy},
			TurnOut{Turn: Turn{"fix the build", []Use{editUse, readUse, bashUse}}, OK: true}},
		{"other harness' prefix: its entry is not a prompt", TurnOfIn{Lines: backwards(prompt, call2, machine), Machine: []string{"Made-up harness:"}, Injected: injectedBy},
			TurnOut{Turn: Turn{"fix the build", []Use{editUse, readUse}}, OK: true}},
		{"no prefix: the same entry is the person's", TurnOfIn{Lines: backwards(prompt, call2, machine), Injected: injectedBy},
			TurnOut{Turn: Turn{Prompt: "Made-up harness: the job ended"}, OK: true}},
		{"a side chain is passed over", TurnOfIn{Lines: backwards(prompt, side), Injected: injectedBy}, TurnOut{Turn: Turn{Prompt: "fix the build"}, OK: true}},
		{"a subagent's own transcript: the side chain is the thread", TurnOfIn{Lines: backwards(`{"type":"user","isSidechain":true,"message":{"content":"do it"}}`, side), Agent: true, Injected: injectedBy},
			TurnOut{Turn: Turn{"do it", []Use{{Name: "Grep", Input: json.RawMessage(`{}`)}}}, OK: true}},
		{"no injected answer: every prompt text is the person's", TurnOfIn{Lines: backwards(notif)},
			TurnOut{Turn: Turn{Prompt: "<task-notification>build finished</task-notification>"}, OK: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := TurnOf(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestTurnOfStopsAtThePrompt(t *testing.T) {
	read := 0
	lines := func(yield func([]byte) bool) {
		for _, l := range []string{call2, prompt, oldPrompt} {
			read++
			if !yield([]byte(l)) {
				return
			}
		}
	}
	for _, c := range []struct {
		name      string
		wantReads int
	}{{"the walk ends at the first typed prompt: the older line is never read", 2}} {
		t.Run(c.name, func(t *testing.T) {
			read = 0
			TurnOf(TurnOfIn{Lines: lines, Injected: injectedBy})
			if read != c.wantReads {
				t.Errorf("%d lines read, want %d", read, c.wantReads)
			}
		})
	}
}

func TestUsed(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UsedIn
		want UsedOut
	}{
		{"the last main-thread assistant message: 1+200+5, not the subagent's 9000", UsedIn{backwards(prompt, call1, result, side, call2, meta)}, UsedOut{206}},
		{"an earlier message when it is the last with usage: 3+100+10", UsedIn{backwards(prompt, call1, result)}, UsedOut{113}},
		{"only a subagent's usage is none", UsedIn{backwards(prompt, side)}, UsedOut{}},
		{"no usage", UsedIn{backwards(prompt)}, UsedOut{}},
		{"no lines", UsedIn{backwards()}, UsedOut{}},
		{"a line that names usage but is not json is passed over", UsedIn{backwards(call1, `"usage" nope`)}, UsedOut{113}},
		{"a zero usage is passed over for an older one", UsedIn{backwards(call1, `{"type":"assistant","message":{"usage":{"input_tokens":0}}}`)}, UsedOut{113}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Used(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
