// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package gate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func notes(pairs ...string) []store.KV {
	var out []store.KV
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, store.KV{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

func gates(t *testing.T, pairs ...string) Gates {
	t.Helper()
	p := Parse(ParseIn{KVs: notes(pairs...)})
	if len(p.Bad) > 0 {
		t.Fatalf("bad notes: %v", p.Bad)
	}
	return p.Gates
}

func use(name, input string) know.Use { return know.Use{Name: name, Input: json.RawMessage(input)} }

func bash(c string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": c})
	return b
}

func TestEveryGateIsOffUntilItsNoteSaysOn(t *testing.T) {
	if g := gates(t); g.Any() {
		t.Fatalf("no notes, no gate: %v", g.On())
	}
	if g := gates(t, "hook/gate/wake", "off", "hook/gate/act/tool", "Edit"); g.Any() {
		t.Fatalf("off and a parameter alone turn nothing on: %v", g.On())
	}
	g := gates(t, "hook/gate/wake", "on", "hook/gate/act", "ON", "hook/gate/look", "on", "hook/gate/lookmcp", "on", "hook/gate/recall", "on")
	if got := strings.Join(g.On(), " "); got != "wake act look lookmcp recall" {
		t.Fatalf("all on: %q", got)
	}
}

func TestABadParameterKeepsItsGateOffAndIsNamed(t *testing.T) {
	p := Parse(ParseIn{KVs: notes("hook/gate/wake", "on", "hook/gate/wake/below", "x", "hook/gate/act", "on", "hook/gate/act/bash", "(", "hook/gate/nope", "on", "hook/gate/look", "on", "hook/gate/look/color", "red")})
	if p.Gates.Any() {
		t.Fatalf("a gate built from half its notes stays off: %v", p.Gates.On())
	}
	for _, k := range []string{"hook/gate/wake/below", "hook/gate/act/bash", "hook/gate/nope", "hook/gate/look/color"} {
		if !strings.Contains(strings.Join(p.Bad, " "), k) {
			t.Fatalf("%s not named in %v", k, p.Bad)
		}
	}
}

func TestWakeGate(t *testing.T) {
	g := gates(t, "hook/gate/wake", "on")
	owed := []string{"wake"}
	cases := []struct {
		name  string
		tool  string
		input json.RawMessage
		owed  []string
		pct   int
		deny  bool
	}{
		{"an edit while owed and the context small", "Edit", json.RawMessage(`{"file_path":"a"}`), owed, 5, true},
		{"a commit while owed and small", "Bash", bash("cd x\ngit commit -m y"), owed, 5, true},
		{"nothing owed", "Edit", json.RawMessage(`{}`), nil, 5, false},
		{"the context at the threshold", "Edit", json.RawMessage(`{}`), owed, 15, false},
		{"the context unknown", "Edit", json.RawMessage(`{}`), owed, -1, false},
		{"a read", "Read", json.RawMessage(`{"file_path":"a"}`), owed, 5, false},
		{"a read by shell", "Bash", bash("ls -la"), owed, 5, false},
		{"the wake's own step", "Bash", bash("chatlog wake --dump /tmp/x > /tmp/out"), owed, 5, false},
		{"writing the done key", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"sit/wake/done":"LOADED"}}`), owed, 5, false},
		{"writing another note", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"now/x":"y"}}`), owed, 5, true},
		{"a done key with a delete", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"sit/wake/done":"L"},"del":["rule/a"]}`), owed, 5, true},
	}
	for _, c := range cases {
		d := g.PreToolUse(CallIn{Tool: c.tool, Input: c.input, Owed: c.owed, UsedPct: c.pct})
		if (d.Deny != "") != c.deny {
			t.Errorf("%s: deny=%q, want deny %v", c.name, d.Deny, c.deny)
		}
	}
	if d := g.PreToolUse(CallIn{Tool: "Edit", Owed: owed, UsedPct: 3}); !strings.Contains(d.Deny, "kv_write sit/wake/done") {
		t.Fatalf("the refusal names the key that ends it: %q", d.Deny)
	}
	g = gates(t, "hook/gate/wake", "on", "hook/gate/wake/below", "50")
	if d := g.PreToolUse(CallIn{Tool: "Edit", Owed: owed, UsedPct: 40}); d.Deny == "" {
		t.Fatal("below=50 refuses at 40%")
	}
}

func TestActGate(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/skip", "^fleet tick:")
	plain := know.Turn{Prompt: "fix it", Uses: []know.Use{use("Read", `{}`)}}
	withRecall := know.Turn{Prompt: "fix it", Uses: []know.Use{use("mcp__chatlog__kv_search", `{"query":"x"}`)}}
	withScout := know.Turn{Prompt: "fix it", Uses: []know.Use{use("Agent", `{"subagent_type":"scout"}`)}}
	cases := []struct {
		name  string
		tool  string
		input json.RawMessage
		turn  know.Turn
		deny  bool
	}{
		{"an edit before any recall", "Edit", json.RawMessage(`{}`), plain, true},
		{"a commit on line 2 before any recall", "Bash", bash("cd /x\ngit commit -m y"), plain, true},
		{"an agent that is not a scout", "Agent", json.RawMessage(`{"subagent_type":"general-purpose"}`), plain, true},
		{"after a recall", "Edit", json.RawMessage(`{}`), withRecall, false},
		{"after a scout", "Edit", json.RawMessage(`{}`), withScout, false},
		{"a read", "Bash", bash("ls"), plain, false},
		{"starting a scout", "Agent", json.RawMessage(`{"subagent_type":"scout"}`), plain, false},
		{"a skipped prompt", "Edit", json.RawMessage(`{}`), know.Turn{Prompt: "fleet tick: x"}, false},
	}
	for _, c := range cases {
		d := g.PreToolUse(CallIn{Tool: c.tool, Input: c.input, Turn: c.turn, HasTurn: true})
		if (d.Deny != "") != c.deny {
			t.Errorf("%s: deny=%q, want deny %v", c.name, d.Deny, c.deny)
		}
	}
	if d := g.PreToolUse(CallIn{Tool: "Edit", Turn: plain}); d.Deny != "" {
		t.Fatal("no turn read: the gate passes rather than judge blind")
	}
}

func TestLookGate(t *testing.T) {
	g := gates(t, "hook/gate/look", "on", "hook/gate/look/pass", `^ssh prod`)
	grep := use("Bash", string(bash("grep -rn x .")))
	turn := func(n int, extra ...know.Use) know.Turn {
		var u []know.Use
		for range n {
			u = append(u, grep)
		}
		return know.Turn{Prompt: "where is x", Uses: append(u, extra...)}
	}
	call := func(tr know.Turn, c string, pct int, sub bool) Decision {
		return g.PreToolUse(CallIn{Tool: "Bash", Input: bash(c), Turn: tr, HasTurn: true, UsedPct: pct, Subagent: sub})
	}
	if d := call(turn(1), "grep -rn y .", 10, false); d.Deny != "" || d.Context != "" {
		t.Fatalf("2nd lookup is free: %+v", d)
	}
	if d := call(turn(2), "find . -name y", 10, false); d.Deny != "" || !strings.Contains(d.Context, "lookup #3") {
		t.Fatalf("3rd lookup is the reminder: %+v", d)
	}
	if d := call(turn(3), "rg y", 10, false); !strings.Contains(d.Deny, "lookup #4") {
		t.Fatalf("4th lookup is refused: %+v", d)
	}
	if d := call(turn(3, use("Agent", `{"subagent_type":"scout"}`)), "rg y", 10, false); d.Deny != "" {
		t.Fatalf("a scout ran: passes: %+v", d)
	}
	if d := call(turn(3), "ssh prod grep x", 10, false); d.Deny != "" {
		t.Fatalf("the pass pattern passes: %+v", d)
	}
	if d := call(turn(5), "grep -rn y .", 10, true); d.Deny != "" || d.Context != "" {
		t.Fatalf("a subagent's lookups are never counted: %+v", d)
	}
	if d := call(turn(5), "go test ./... | grep FAIL", 10, false); d.Deny != "" {
		t.Fatalf("a grep inside a pipe is work, not a lookup: %+v", d)
	}
	if d := call(turn(5), "cat <<EOF > brief\ngrep x\nEOF", 10, false); d.Deny != "" {
		t.Fatalf("a heredoc body is text: %+v", d)
	}
	if d := call(turn(0), "grep x", 30, false); d.Deny != "" || !strings.Contains(d.Context, "lookup #1") {
		t.Fatalf("over the high mark the 1st is the reminder: %+v", d)
	}
	if d := call(turn(1), "grep x", 30, false); !strings.Contains(d.Deny, "lookup #2") {
		t.Fatalf("over the high mark the 2nd is refused: %+v", d)
	}
	m := gates(t, "hook/gate/lookmcp", "on")
	mt := know.Turn{Prompt: "q", Uses: []know.Use{use("mcp__chatlog__chat_search", `{}`), use("mcp__chatlog__kv_search", `{}`), use("mcp__chatlog__chat_get", `{}`)}}
	if d := m.PreToolUse(CallIn{Tool: "mcp__chatlog__chat_get", Turn: mt, HasTurn: true, UsedPct: 5}); !strings.Contains(d.Deny, "lookmcp") {
		t.Fatalf("4th chatlog lookup refused: %+v", d)
	}
	if d := m.PreToolUse(CallIn{Tool: "mcp__chatlog__kv_write", Turn: mt, HasTurn: true, UsedPct: 5}); d.Deny != "" {
		t.Fatalf("a write is not a lookup: %+v", d)
	}
}

func TestRecallGate(t *testing.T) {
	g := gates(t, "hook/gate/recall", "on")
	ask := know.Turn{Prompt: "why is it red?", Uses: []know.Use{use("Read", `{}`)}}
	cases := []struct {
		name   string
		in     StopIn
		blocks bool
	}{
		{"a question, no recall", StopIn{Turn: ask, HasTurn: true}, true},
		{"a question, already blocked once", StopIn{Turn: ask, HasTurn: true, StopHookActive: true}, false},
		{"no question", StopIn{Turn: know.Turn{Prompt: "fix it"}, HasTurn: true}, false},
		{"a question and a recall", StopIn{Turn: know.Turn{Prompt: "why?", Uses: []know.Use{use("mcp__chatlog__chat_search", `{}`)}}, HasTurn: true}, false},
		{"a question and a scout", StopIn{Turn: know.Turn{Prompt: "why?", Uses: []know.Use{use("Agent", `{"subagent_type":"scout"}`)}}, HasTurn: true}, false},
		{"no turn read", StopIn{Turn: ask}, false},
	}
	for _, c := range cases {
		if got := g.Stop(c.in); (got != "") != c.blocks {
			t.Errorf("%s: block=%q, want %v", c.name, got, c.blocks)
		}
	}
}
