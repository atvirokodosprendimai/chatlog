// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"strings"
	"testing"
)

// x1 is the seen count of a message the session's transcript does not hold yet: the hook's lines all end with it when
// the fixture transcript holds no earlier one.
func x1() string { return " (" + string(rune(0xd7)) + "1 this session)" }

// deniedLine is a made-up transcript entry in the shape Claude Code writes a PreToolUse deny in: a tool_result of a user
// entry holding the reason.
func deniedLine(id, reason string) string {
	return fmt.Sprintf(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":%q,"content":%q}]}}`, id, "PreToolUse:Bash hook error: "+reason)
}

// The seen count end to end, through Run: a transcript that holds the same deny twice before (and an api copy of one,
// which is not counted) makes this deny say it is the third of the session; the reason before the suffix is unchanged.
func TestADenySaysHowOftenItFiredThisSession(t *testing.T) {
	r := newRig(t)
	r.kv("hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/action", "deny not {key}")
	reason := "chatlog hook/on/pretool/no: not go test ./x"
	blob := `{"type":"api-request-blob","message":{"role":"user","content":[{"type":"tool_result","content":"` + reason + `"}]}}`
	tp := r.transcript(userLine, bashCall("t1", "go test ./x"), deniedLine("t1", reason), blob, bashCall("t2", "go test ./x"), deniedLine("t2", reason))
	got := r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"u9","tool_input":{"command":"go test ./x"},"transcript_path":%q}`, tp))
	want := `"permissionDecisionReason":"` + reason + " (" + string(rune(0xd7)) + `3 this session)"`
	if !strings.Contains(got, want) {
		t.Fatalf("want %s in\n%s", want, got)
	}
	// with no earlier deny in the transcript the same deny is the first: x1
	tp = r.transcript(userLine)
	got = r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"u8","tool_input":{"command":"go test ./x"},"transcript_path":%q}`, tp))
	if want := `"permissionDecisionReason":"` + reason + " (" + string(rune(0xd7)) + `1 this session)"`; !strings.Contains(got, want) {
		t.Fatalf("want %s in\n%s", want, got)
	}
}
