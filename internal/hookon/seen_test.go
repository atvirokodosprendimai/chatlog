// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
)

// delivered is a made-up transcript entry in the shape Claude Code keeps a hook's context in, holding line.
func delivered(t *testing.T, line string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": "attachment", "attachment": map[string]any{"type": "hook_additional_context", "content": []string{line}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func seenN(n string) string { return " (" + string(rune(0xd7)) + n + " this session)" }

// Every kind of line Act says finds its own earlier line by its marker, though the count or the vars in it moved: one
// earlier line makes each x2. The transcript port is read once however many lines speak; a nil port adds no count.
func TestEachLineActSaysFindsItsOwnEarlierLine(t *testing.T) {
	cmd := json.RawMessage(`{"command":"go test ./x"}`)
	key := "counter/hook/fail/s1/" + sha16("go test ./x")
	say := notes(t, "hook/on/posttool/tell", "on", "hook/on/posttool/tell/action", "say careful with {key} at {count}")
	deny := notes(t, "hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/action", "deny not {key} x{count}")
	rag := notes(t, "hook/on/prompt/r", "on", "hook/on/prompt/r/counter", "fail", "hook/on/prompt/r/action", "rag")
	ragHits := Match(MatchIn{Event: "prompt", Prompt: "rv unbound", Session: "s1", Notes: rag}).Hits
	reads := 0
	port := func(lines ...string) func() []byte {
		return func() []byte { reads++; return []byte(strings.Join(lines, "\n") + "\n") }
	}
	for _, c := range []struct {
		name string
		in   ActIn
		got  func(ActOut) string
		want string
	}{
		{"say: the fixed text before its first var", ActIn{Hits: Match(MatchIn{Event: "posttool", Tool: "Bash", Input: cmd, Session: "s1", Notes: say}).Hits,
			Counts: map[string]int64{key: 0}, Transcript: port(delivered(t, "careful with ls at 7"+seenN("1")))},
			func(o ActOut) string { return o.Context }, "careful with go test ./x at 0" + seenN("2")},
		{"deny: its head", ActIn{Hits: Match(MatchIn{Event: "pretool", Tool: "Bash", Input: cmd, Session: "s1", Notes: deny}).Hits,
			HasTurn: true, Turn: know.Turn{Prompt: "fix"}, Transcript: port(delivered(t, "chatlog hook/on/pretool/no: not ls x9"))},
			func(o ActOut) string { return o.Deny }, "chatlog hook/on/pretool/no: not go test ./x x0" + seenN("2")},
		{"rag: its keys, whatever its count", ActIn{Hits: ragHits, Counts: map[string]int64{"counter/hook/fail/s1/" + sha16("rv unbound"): 4},
			Found: map[string][]Found{"r": {{"known/x", 0.9, ""}}}, Transcript: port(delivered(t, "memory x3: known/x"))},
			func(o ActOut) string { return o.Context }, "memory x4: known/x" + seenN("2")},
		{"SOLVED and open: each its own", ActIn{Hits: ragHits, Found: map[string][]Found{"r": {{"known/a", 0.9, ""}, {"known/b", 0.95, ""}}},
			Solved:     map[string]map[string][]Solution{"r": {"known/b": {{"rule/1", "one"}}}},
			Transcript: port(delivered(t, "SOLVED: known/b -> rule/1: an older head"), delivered(t, "memory open: known/a"), delivered(t, "memory open: known/a"))},
			func(o ActOut) string { return o.Context }, "SOLVED: known/b -> rule/1: one" + seenN("2") + "\nmemory open: known/a" + seenN("3")},
		{"no port: no count", ActIn{Hits: Match(MatchIn{Event: "pretool", Tool: "Bash", Input: cmd, Session: "s1", Notes: deny}).Hits, HasTurn: true, Turn: know.Turn{Prompt: "fix"}},
			func(o ActOut) string { return o.Deny }, "chatlog hook/on/pretool/no: not go test ./x x0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			reads = 0
			if got := c.got(Act(c.in)); got != c.want {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
			if c.in.Transcript != nil && reads != 1 {
				t.Fatalf("the transcript read %d times, want once", reads)
			}
		})
	}
	// a deny that passes (a recall after the last same call) says nothing and reads no transcript
	reads = 0
	in := ActIn{Hits: Match(MatchIn{Event: "pretool", Tool: "Bash", Input: cmd, Session: "s1", Notes: deny}).Hits, HasTurn: true,
		Turn: know.Turn{Uses: []know.Use{use("mcp__chatlog__kv_search", `{}`)}}, Transcript: port()}
	if o := Act(in); o.Deny != "" || reads != 0 {
		t.Fatalf("a passing deny: %q, %d reads", o.Deny, reads)
	}
}

// A say note whose text has no fixed part of seenMinMarker bytes takes the filled line's own head: its count grows only
// while the filled values stay the same (docs/hooks.md, "The seen count").
func TestSayMarkerNeedsEnoughFixedText(t *testing.T) {
	for _, c := range []struct{ note, line, want string }{
		{"careful with {key}", "careful with ls", "careful with "},
		{"{count} fails: {key}", "3 fails: ls", "3 fails:"},
		{"x{count}: rerun of {key} is refused", "x2: rerun of ls is refused", " is refused"},
		{"no {key}", "no ls", "no ls"},
	} {
		if got := sayMarker(c.note, c.line); got != c.want {
			t.Fatalf("sayMarker(%q, %q) = %q, want %q", c.note, c.line, got, c.want)
		}
	}
}
