// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"testing"
)

// seenFixture is a made-up session journal in the shapes Claude Code writes (names and texts invented): a deny lands as
// a tool_result in a user entry, then as an api-request-blob copy; a hook context lands as a hook_success attachment
// (its stdout echo) and a hook_additional_context attachment.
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

// solvedGo is a context entry as Go's json.Marshal writes it: '>' as a backslash-u003e escape, built here from a rune.
func solvedGo() string {
	return `{"type":"attachment","attachment":{"type":"hook_additional_context","content":["SOLVED: known/b -` + string(rune(92)) + `u003e rule/1: x"]}}`
}

func TestCountSeen(t *testing.T) {
	const deny = "chatlog hook/on/pretool/g-demo:"
	for _, c := range []struct {
		name string
		in   SeenIn
		want SeenOut
	}{
		{"no hit", SeenIn{seenFixture(otherDeny, ctxAdded), deny}, SeenOut{0}},
		{"one hit, its api copy not counted", SeenIn{seenFixture(denyUser, denyBlob), deny}, SeenOut{1}},
		{"marker twice in one entry counts once", SeenIn{seenFixture(denyTwice), deny}, SeenOut{1}},
		{"other marker", SeenIn{seenFixture(denyUser, denyUser), "chatlog hook/on/pretool/g-other:"}, SeenOut{0}},
		{"a subagent entry counts (no agent split)", SeenIn{seenFixture(denyUser, denySide), deny}, SeenOut{2}},
		{"the model's own words do not count", SeenIn{seenFixture(saidByModel, denyUser), deny}, SeenOut{1}},
		{"a context counts once, not its stdout echo", SeenIn{seenFixture(ctxEcho, ctxAdded, ctxEcho, ctxAdded), ": k/one k/two"}, SeenOut{2}},
		{"a marker JSON escapes", SeenIn{seenFixture(quoted, quoted), `chatlog gate "look":`}, SeenOut{2}},
		{"a marker as a Go writer escapes it (HTML)", SeenIn{seenFixture(solvedGo()), "SOLVED: known/b -> rule/1"}, SeenOut{1}},
		{"empty marker counts nothing", SeenIn{seenFixture(denyUser), ""}, SeenOut{0}},
		{"empty transcript", SeenIn{nil, deny}, SeenOut{0}},
		{"a cut last line without newline still counts", SeenIn{[]byte(denyUser), deny}, SeenOut{1}},
		{"a line that is no JSON does not count", SeenIn{seenFixture("garbage " + deny), deny}, SeenOut{0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CountSeen(c.in); got != c.want {
				t.Fatalf("CountSeen = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestSeen pins the suffix: the count of earlier entries plus this one, after the line unchanged.
func TestSeen(t *testing.T) {
	times := string(rune(0xd7)) // the multiplication sign, built here: a typed escape is decoded before the file
	const deny = "chatlog hook/on/pretool/g-demo:"
	line := deny + " use the other tool"
	for _, c := range []struct {
		name string
		in   SeenLineIn
		want SeenLineOut
	}{
		{"first time", SeenLineIn{Line: line, Marker: deny}, SeenLineOut{line + " (" + times + "1 this session)"}},
		{"two before", SeenLineIn{Line: line, Marker: deny, Transcript: seenFixture(denyUser, denyBlob, denyUser)}, SeenLineOut{line + " (" + times + "3 this session)"}},
		{"an empty line stays empty", SeenLineIn{Marker: deny, Transcript: seenFixture(denyUser)}, SeenLineOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Seen(c.in); got != c.want {
				t.Fatalf("Seen = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSeenSuffix(t *testing.T) {
	times := string(rune(0xd7))
	for _, c := range []struct {
		name string
		in   SeenSuffixIn
		want SeenSuffixOut
	}{
		{"one", SeenSuffixIn{1}, SeenSuffixOut{" (" + times + "1 this session)"}},
		{"twelve", SeenSuffixIn{12}, SeenSuffixOut{" (" + times + "12 this session)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SeenSuffix(c.in); got != c.want {
				t.Fatalf("SeenSuffix = %q, want %q", got, c.want)
			}
		})
	}
}

// TestSeenHead pins the one marker rule: a text up to its first ": " (the colon kept), else the whole, clipped at a rune's start.
func TestSeenHead(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SeenHeadIn
		want SeenHeadOut
	}{
		{"up to the first colon and space", SeenHeadIn{"chatlog gate act: recall first: then act"}, SeenHeadOut{"chatlog gate act:"}},
		{"no colon", SeenHeadIn{"no colon here"}, SeenHeadOut{"no colon here"}},
		{"empty", SeenHeadIn{}, SeenHeadOut{}},
		{"a colon without a space is no head", SeenHeadIn{"a:b no space"}, SeenHeadOut{"a:b no space"}},
		{"clipped at the max", SeenHeadIn{strings.Repeat("y", 300)}, SeenHeadOut{strings.Repeat("y", SeenHeadMax)}},
		{"clipped at a rune's start", SeenHeadIn{strings.Repeat("y", SeenHeadMax-1) + "ąą"}, SeenHeadOut{strings.Repeat("y", SeenHeadMax-1)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SeenHead(c.in); got != c.want {
				t.Fatalf("SeenHead = %q, want %q", got, c.want)
			}
		})
	}
}
