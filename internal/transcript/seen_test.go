// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package transcript

import (
	"strings"
	"testing"
)

// seenFixture is a made-up session journal in the shapes Claude Code writes (entries sampled from a real transcript on
// 2026-12-13, names and texts invented): a deny lands as a tool_result in a user entry, then as an api-request-blob copy;
// a hook context lands as a hook_success attachment (its stdout echo) and a hook_additional_context attachment.
func seenFixture(lines ...string) []byte { return []byte(strings.Join(lines, "\n") + "\n") }

const (
	denyUser    = `{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","content":"PreToolUse:Bash hook error: chatlog hook/on/pretool/g-demo: use the other tool"}]}}`
	denyBlob    = `{"type":"api-request-blob","message":{"role":"user","content":[{"type":"tool_result","content":"PreToolUse:Bash hook error: chatlog hook/on/pretool/g-demo: use the other tool"}]}}`
	denyTwice   = `{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","content":"chatlog hook/on/pretool/g-demo: a"},{"type":"tool_result","content":"chatlog hook/on/pretool/g-demo: b"}]}}`
	denySide    = `{"type":"user","isSidechain":true,"message":{"role":"user","content":[{"type":"tool_result","content":"chatlog hook/on/pretool/g-demo: from a subagent"}]}}`
	saidByModel = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"the hook said chatlog hook/on/pretool/g-demo: again"}]}}`
	ctxEcho     = `{"type":"attachment","attachment":{"type":"hook_success","stdout":"{\"hookSpecificOutput\":{\"additionalContext\":\"memory: k/one k/two\"}}"}}`
	ctxAdded    = `{"type":"attachment","attachment":{"type":"hook_additional_context","content":["memory: k/one k/two"]}}`
	quoted      = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"chatlog gate \"look\": stop"}]}}`
	otherDeny   = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"chatlog hook/on/pretool/g-other: no"}]}}`
)

// solvedGo is a context entry as Go's json.Marshal writes it: '>' as a backslash-u003e escape, built here from a rune
// (an escape typed in a tool call is decoded before it reaches the file).
func solvedGo() string {
	return `{"type":"attachment","attachment":{"type":"hook_additional_context","content":["SOLVED: known/b -` + string(rune(92)) + `u003e rule/1: x"]}}`
}

func TestCountSeen(t *testing.T) {
	const deny = "chatlog hook/on/pretool/g-demo:"
	cases := []struct {
		name       string
		transcript []byte
		marker     string
		want       int
	}{
		{"no hit", seenFixture(otherDeny, ctxAdded), deny, 0},
		{"one hit, its api copy not counted", seenFixture(denyUser, denyBlob), deny, 1},
		{"marker twice in one entry counts once", seenFixture(denyTwice), deny, 1},
		{"other marker", seenFixture(denyUser, denyUser), "chatlog hook/on/pretool/g-other:", 0},
		{"a subagent entry counts (no agent split)", seenFixture(denyUser, denySide), deny, 2},
		{"the model's own words do not count", seenFixture(saidByModel, denyUser), deny, 1},
		{"a context counts once, not its stdout echo", seenFixture(ctxEcho, ctxAdded, ctxEcho, ctxAdded), ": k/one k/two", 2},
		{"a marker JSON escapes", seenFixture(quoted, quoted), `chatlog gate "look":`, 2},
		{"a marker as a Go writer escapes it (HTML)", seenFixture(solvedGo()), "SOLVED: known/b -> rule/1", 1},
		{"empty marker counts nothing", seenFixture(denyUser), "", 0},
		{"empty transcript", nil, deny, 0},
		{"a cut last line without newline still counts", []byte(denyUser), deny, 1},
		{"a line that is no JSON does not count", seenFixture("garbage " + deny), deny, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CountSeen(SeenIn{Transcript: c.transcript, Marker: c.marker}).N; got != c.want {
				t.Fatalf("CountSeen = %d, want %d", got, c.want)
			}
		})
	}
}

// TestSeen pins the suffix: the count of earlier entries plus this one, after the line unchanged.
func TestSeen(t *testing.T) {
	times := string(rune(0xd7)) // the multiplication sign, built here: a typed escape is decoded before the file
	const deny = "chatlog hook/on/pretool/g-demo:"
	line := deny + " use the other tool"
	cases := []struct {
		name       string
		transcript []byte
		want       string
	}{
		{"first time", nil, line + " (" + times + "1 this session)"},
		{"two before", seenFixture(denyUser, denyBlob, denyUser), line + " (" + times + "3 this session)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Seen(SeenLineIn{Line: line, Marker: deny, Transcript: c.transcript}); got != c.want {
				t.Fatalf("Seen = %q, want %q", got, c.want)
			}
		})
	}
	if got := Seen(SeenLineIn{Line: "", Marker: deny}); got != "" {
		t.Fatalf("an empty line stays empty, got %q", got)
	}
}

// TestSeenHead pins the one marker rule: a text up to its first ": " (the colon kept), else the whole, clipped.
func TestSeenHead(t *testing.T) {
	cases := []struct{ in, want string }{
		{"chatlog gate act: recall first: then act", "chatlog gate act:"},
		{"no colon here", "no colon here"},
		{"", ""},
		{"a:b no space", "a:b no space"},
		{strings.Repeat("y", 300), strings.Repeat("y", SeenHeadMax)},
	}
	for _, c := range cases {
		if got := SeenHead(c.in); got != c.want {
			t.Fatalf("SeenHead(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
