// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package gate

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

func notes(pairs ...string) []store.KV {
	var out []store.KV
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, store.KV{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

// testRoles is a made-up setup: helper agents count as a recall and pass the act gate, situations live under case/.
var testRoles = system.Resolve(system.ResolveIn{Notes: []system.Note{
	{Key: "system/gate_helper", Value: "helper"},
	{Key: "system/gate_helpers", Value: "helper"},
	{Key: "system/situations", Value: "case/"},
}}).Roles

func gates(t *testing.T, pairs ...string) Gates {
	t.Helper()
	p := Parse(ParseIn{KVs: notes(pairs...), Roles: testRoles})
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
		{"writing the done key", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"case/wake/done":"LOADED"}}`), owed, 5, false},
		{"writing another note", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"now/x":"y"}}`), owed, 5, true},
		{"a done key with a delete", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"case/wake/done":"L"},"del":["rule/a"]}`), owed, 5, true},
	}
	for _, c := range cases {
		d := g.PreToolUse(CallIn{Tool: c.tool, Input: c.input, Owed: c.owed, UsedPct: c.pct})
		if (d.Deny != "") != c.deny {
			t.Errorf("%s: deny=%q, want deny %v", c.name, d.Deny, c.deny)
		}
	}
	if d := g.PreToolUse(CallIn{Tool: "Edit", Owed: owed, UsedPct: 3}); !strings.Contains(d.Deny, "write case/wake/done") {
		t.Fatalf("the refusal names the key that ends it: %q", d.Deny)
	}
	g = gates(t, "hook/gate/wake", "on", "hook/gate/wake/below", "50")
	if d := g.PreToolUse(CallIn{Tool: "Edit", Owed: owed, UsedPct: 40}); d.Deny == "" {
		t.Fatal("below=50 refuses at 40%")
	}
}

func TestActGate(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/act/skip", "^auto tick:")
	plain := know.Turn{Prompt: "fix it", Uses: []know.Use{use("Read", `{}`)}}
	withRecall := know.Turn{Prompt: "fix it", Uses: []know.Use{use("mcp__chatlog__kv_search", `{"query":"x"}`)}}
	withScout := know.Turn{Prompt: "fix it", Uses: []know.Use{use("Agent", `{"subagent_type":"helper"}`)}}
	cases := []struct {
		name  string
		tool  string
		input json.RawMessage
		turn  know.Turn
		deny  bool
	}{
		{"an edit before any recall", "Edit", json.RawMessage(`{}`), plain, true},
		{"a commit on line 2 before any recall", "Bash", bash("cd /x\ngit commit -m y"), plain, true},
		{"an agent that is not a helper", "Agent", json.RawMessage(`{"subagent_type":"general-purpose"}`), plain, true},
		{"after a recall", "Edit", json.RawMessage(`{}`), withRecall, false},
		{"after a helper", "Edit", json.RawMessage(`{}`), withScout, false},
		{"a read", "Bash", bash("ls"), plain, false},
		{"starting a helper", "Agent", json.RawMessage(`{"subagent_type":"helper"}`), plain, false},
		{"a skipped prompt", "Edit", json.RawMessage(`{}`), know.Turn{Prompt: "auto tick: x"}, false},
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
	g := gates(t, "hook/gate/look", "on", "hook/gate/look/pass", `^rg --files`)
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
	if d := call(turn(3, use("Agent", `{"subagent_type":"helper"}`)), "rg y", 10, false); d.Deny != "" {
		t.Fatalf("a scout ran: passes: %+v", d)
	}
	if d := call(turn(3), "rg --files", 10, false); d.Deny != "" {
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
		{"a question and a helper", StopIn{Turn: know.Turn{Prompt: "why?", Uses: []know.Use{use("Agent", `{"subagent_type":"helper"}`)}}, HasTurn: true}, false},
		{"no turn read", StopIn{Turn: ask}, false},
	}
	for _, c := range cases {
		if got := g.Stop(c.in); (got != "") != c.blocks {
			t.Errorf("%s: block=%q, want %v", c.name, got, c.blocks)
		}
	}
}

func TestEachGateSetOffAnswersNothing(t *testing.T) {
	ask := know.Turn{Prompt: "why?", Uses: []know.Use{use("Bash", string(bash("grep a"))), use("Bash", string(bash("grep b"))), use("Bash", string(bash("grep c"))),
		use("mcp__chatlog__chat_get", `{}`), use("mcp__chatlog__chat_get", `{}`), use("mcp__chatlog__chat_get", `{}`)}}
	for _, name := range Names {
		for _, v := range []string{"on", "off"} {
			g := gates(t, Prefix+name, v)
			pre := []Decision{
				g.PreToolUse(CallIn{Tool: "Edit", Owed: []string{"w"}, UsedPct: 1, Turn: know.Turn{Prompt: "why?"}, HasTurn: true}),
				g.PreToolUse(CallIn{Tool: "Bash", Input: bash("grep d"), Turn: ask, HasTurn: true, UsedPct: 1}),
				g.PreToolUse(CallIn{Tool: "mcp__chatlog__chat_get", Turn: ask, HasTurn: true, UsedPct: 1}),
			}
			stop := g.Stop(StopIn{Turn: ask, HasTurn: true})
			answered := stop != ""
			for _, d := range pre {
				answered = answered || d.Deny != "" || d.Context != "" || d.Recall != ""
			}
			if answered != (v == "on") {
				t.Errorf("%s = %s: answered %v (%+v, stop %q)", name, v, answered, pre, stop)
			}
		}
	}
}

func TestParseNamesEveryValueThatDoesNotRead(t *testing.T) {
	for _, c := range []struct{ key, val string }{
		{"hook/gate/wake", "yes"}, {"hook/gate/wake/below", "-1"}, {"hook/gate/look/n", "0"}, {"hook/gate/look/nhigh", "0"},
		{"hook/gate/lookmcp/high", "x"}, {"hook/gate/act/tool", "a)|(b"},
	} {
		on, _, _ := strings.Cut(strings.TrimPrefix(c.key, Prefix), "/")
		p := Parse(ParseIn{KVs: notes(Prefix+on, "on", c.key, c.val)})
		if !slices.Contains(p.Bad, c.key) || p.Gates.Any() && c.key != Prefix+on {
			t.Errorf("%s = %q: bad %v, on %v", c.key, c.val, p.Bad, p.Gates.On())
		}
	}
	if p := Parse(ParseIn{KVs: notes("hook/gate/look", "on", "hook/gate/look/high", "0")}); len(p.Bad) > 0 || len(p.Gates.Look) != 1 {
		t.Fatalf("high = 0 is no high mark, not an error: %+v", p)
	}
}

func TestNamesAndDefaultsAgree(t *testing.T) {
	if len(Names) != len(defaults) {
		t.Fatalf("%d names, %d defaults", len(Names), len(defaults))
	}
	for _, n := range Names {
		if g := gates(t, Prefix+n, "on"); len(g.On()) != 1 || g.On()[0] != n {
			t.Errorf("%s on with its defaults: %v", n, g.On())
		}
	}
}

func TestWakeGateEdges(t *testing.T) {
	g := gates(t, "hook/gate/wake", "on")
	owed := []string{"wake"}
	for _, c := range []struct {
		name  string
		tool  string
		input json.RawMessage
		sub   bool
		deny  bool
	}{
		{"a change chained after the wake's step", "Bash", bash("chatlog wake --dump /tmp/x && git commit -m y"), false, true},
		{"a read that drops its errors", "Bash", bash("grep x f 2>/dev/null"), false, false},
		{"a read whose pattern says write", "Bash", bash("grep -rn write f"), false, false},
		{"a push from another directory", "Bash", bash("git -C repo push"), false, true},
		{"a redirect into a file", "Bash", bash("echo x > ~/f"), false, true},
		{"an empty set", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{}}`), false, true},
		{"a global situation key", "mcp__chatlog__kv_write", json.RawMessage(`{"set":{"global/case/wake/done":"L"}}`), false, false},
		{"a subagent's edit", "Edit", json.RawMessage(`{}`), true, false},
	} {
		if d := g.PreToolUse(CallIn{Tool: c.tool, Input: c.input, Owed: owed, UsedPct: 5, Subagent: c.sub}); (d.Deny != "") != c.deny {
			t.Errorf("%s: deny=%q, want %v", c.name, d.Deny, c.deny)
		}
	}
}

func TestActGateEdges(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/autorecall", "off")
	plain := know.Turn{Prompt: "go"}
	if d := g.PreToolUse(CallIn{Tool: "Task", Input: json.RawMessage(`{"subagent_type":"general-purpose"}`), Turn: plain, HasTurn: true}); d.Deny == "" {
		t.Fatal("a Task agent that is not a helper is a changing call")
	}
	if d := g.PreToolUse(CallIn{Tool: "Task", Input: json.RawMessage(`{"subagent_type":"helper"}`), Turn: plain, HasTurn: true}); d.Deny != "" {
		t.Fatal("a Task helper passes")
	}
	scouted := know.Turn{Prompt: "go", Uses: []know.Use{use("Task", `{"subagent_type":"helper"}`)}}
	if d := g.PreToolUse(CallIn{Tool: "Edit", Turn: scouted, HasTurn: true}); d.Deny != "" {
		t.Fatal("a Task helper counts as the recall")
	}
}

func TestLookCountsTheCallOnceWhenTheTranscriptHasItAlready(t *testing.T) {
	g := gates(t, "hook/gate/look", "on")
	g1 := know.Use{Name: "Bash", Input: bash("grep a"), ID: "t1"}
	g2 := know.Use{Name: "Bash", Input: bash("grep b"), ID: "t2"}
	cur := know.Use{Name: "Bash", Input: bash("grep c"), ID: "t3"}
	with := g.PreToolUse(CallIn{Tool: "Bash", Input: cur.Input, ToolUseID: "t3", Turn: know.Turn{Uses: []know.Use{g1, g2, cur}}, HasTurn: true, UsedPct: 1})
	without := g.PreToolUse(CallIn{Tool: "Bash", Input: cur.Input, ToolUseID: "t3", Turn: know.Turn{Uses: []know.Use{g1, g2}}, HasTurn: true, UsedPct: 1})
	if with != without || !strings.Contains(with.Context, "lookup #3") {
		t.Fatalf("with %+v, without %+v", with, without)
	}
}

func TestNeedsReadsOnlyForACallAGateLooksAt(t *testing.T) {
	g := gates(t, "hook/gate/wake", "on", "hook/gate/act", "on", "hook/gate/look", "on")
	if turn, pct, owed := g.Needs("Read", json.RawMessage(`{}`), false); turn || pct || owed {
		t.Fatalf("a read needs nothing: %v %v %v", turn, pct, owed)
	}
	if turn, pct, owed := g.Needs("Edit", json.RawMessage(`{}`), false); !turn || !pct || !owed {
		t.Fatalf("an edit: the act gate's turn, the wake gate's context and owed: %v %v %v", turn, pct, owed)
	}
	if turn, pct, owed := g.Needs("Bash", bash("grep x ."), false); !turn || !pct || owed {
		t.Fatalf("a lookup: the turn and the context: %v %v %v", turn, pct, owed)
	}
	if _, pct, owed := g.Needs("Edit", json.RawMessage(`{}`), true); pct || owed {
		t.Fatal("a subagent's edit is not the wake's")
	}
}

// Turning a gate off is never refused, whatever the gates' notes say: else one note could lock a session out of the write
// that undoes it.
func TestTurningAGateOffIsNeverRefused(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/tool", ".*", "hook/gate/act/recall", "", "hook/gate/act/agents", "",
		"hook/gate/wake", "on", "hook/gate/wake/tool", ".*", "hook/gate/wake/below", "100")
	locked := CallIn{Tool: "mcp__chatlog__kv_write", Turn: know.Turn{Prompt: "x"}, HasTurn: true, Owed: []string{"w"}, UsedPct: 50}
	for input, pass := range map[string]bool{
		`{"set":{"hook/gate/act":"off","global/hook/gate/wake":"OFF"}}`: true,
		`{"del":["hook/gate/act","hook/gate/act/tool"]}`:                true,
		`{"set":{"hook/gate/act":"on"}}`:                                false,
		`{"set":{"hook/gate/act/tool":"off"}}`:                          false,
		`{"set":{"hook/gate/act":"off","now/x":"y"}}`:                   false,
		`{"set":{"now/x":"y"}}`:                                         false,
	} {
		in := locked
		in.Input = json.RawMessage(input)
		if d := g.PreToolUse(in); (d.Deny == "") != pass {
			t.Errorf("%s: deny %q, want pass %v", input, d.Deny, pass)
		}
	}
	if p := Parse(ParseIn{KVs: notes("hook/gate/wake", "on", "hook/gate/wake/below", "101")}); p.Gates.Wake != nil {
		t.Fatal("below is a percent: 101 is refused")
	}
}

// The act gate's autorecall (autorecall_words.md): an Agent call with no recall in its turn, act on with its defaults,
// is not refused: the gate says what to search and lets it pass. Each case is its own subtest.
func TestActAutoRecallPassesTheFirstActingCall(t *testing.T) {
	g := gates(t, "hook/gate/act", "on")
	agent := json.RawMessage(`{"description":"deploy app conf","prompt":"copy the conf first","subagent_type":"general-purpose"}`)
	first := Decision{Recall: "deploy app conf\ncopy the conf first"}
	cur := know.Use{Name: "Agent", Input: agent, ID: "t1"}
	t.Run("the first acting call passes with the text to search", func(t *testing.T) {
		if d := g.PreToolUse(CallIn{Tool: "Agent", Input: agent, Turn: know.Turn{Prompt: "go"}, HasTurn: true, ToolUseID: "t1"}); d != first {
			t.Fatalf("got %+v, want %+v", d, first)
		}
	})
	t.Run("the call itself in the transcript is not an earlier one", func(t *testing.T) {
		if d := g.PreToolUse(CallIn{Tool: "Agent", Input: agent, Turn: know.Turn{Prompt: "go", Uses: []know.Use{cur}}, HasTurn: true, ToolUseID: "t1"}); d != first {
			t.Fatalf("got %+v, want %+v", d, first)
		}
	})
	t.Run("a later acting call of the turn is not searched again", func(t *testing.T) {
		if d := g.PreToolUse(CallIn{Tool: "Edit", Input: json.RawMessage(`{"file_path":"a","new_string":"b"}`), Turn: know.Turn{Prompt: "go", Uses: []know.Use{cur}}, HasTurn: true, ToolUseID: "t2"}); d != (Decision{}) {
			t.Fatalf("got %+v", d)
		}
	})
	for _, c := range []struct {
		tool  string
		input json.RawMessage
		want  string
	}{
		{"Bash", bash("git commit -m 'fix the deploy'"), "git commit -m 'fix the deploy'"},
		{"Edit", json.RawMessage(`{"file_path":"a.go","old_string":"x","new_string":"y"}`), "a.go\ny"},
		{"MultiEdit", json.RawMessage(`{"file_path":"a.go","edits":[{"new_string":"y"},{"new_string":"z"}]}`), "a.go\ny\nz"},
		{"NotebookEdit", json.RawMessage(`{"other":"p"}`), `{"other":"p"}`},
	} {
		t.Run("the text of "+c.tool, func(t *testing.T) {
			if d := g.PreToolUse(CallIn{Tool: c.tool, Input: c.input, Turn: know.Turn{Prompt: "go"}, HasTurn: true}); d != (Decision{Recall: c.want}) {
				t.Fatalf("got %+v, want recall %q", d, c.want)
			}
		})
	}
	t.Run("autorecall off is the refusal of before", func(t *testing.T) {
		off := gates(t, "hook/gate/act", "on", "hook/gate/act/autorecall", " Off ")
		if d := off.PreToolUse(CallIn{Tool: "Agent", Input: agent, Turn: know.Turn{Prompt: "go"}, HasTurn: true}); d.Deny == "" || d.Recall != "" {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("a value neither on nor off keeps act off and is named", func(t *testing.T) {
		if p := Parse(ParseIn{KVs: notes("hook/gate/act", "on", "hook/gate/act/autorecall", "maybe")}); p.Gates.Act != nil || !slices.Contains(p.Bad, "hook/gate/act/autorecall") {
			t.Fatalf("got %+v", p)
		}
	})
}

// The text is capped at MaxActionText bytes, each part cut to what is left, on a rune boundary (R2 1).
func TestActionTextIsCappedOnARune(t *testing.T) {
	big := strings.Repeat("é", MaxActionText) // 2 bytes a rune: twice the cap in one part
	in, _ := json.Marshal(map[string]string{"file_path": "a.go", "content": big, "new_string": "late"})
	got := actionText("Write", in)
	if len(got) > MaxActionText || !utf8.ValidString(got) || !strings.HasPrefix(got, "a.go\néé") || strings.Contains(got, "late") {
		t.Fatalf("%d bytes, valid %v, starts %q", len(got), utf8.ValidString(got), got[:min(len(got), 10)])
	}
	if got := actionText("mcp__x__plan_write", json.RawMessage(`{"plan_text":"`+big+`"}`)); len(got) > MaxActionText || !utf8.ValidString(got) {
		t.Fatalf("the JSON fallback is capped too: %d bytes", len(got))
	}
}

// A helper's start is the recall act asks for, also when agents does not list it: nothing at all is answered.
func TestActCountsAScoutStartAsTheRecall(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/act/agents", "")
	if d := g.PreToolUse(CallIn{Tool: "Agent", Input: json.RawMessage(`{"subagent_type":"helper"}`), Turn: know.Turn{Prompt: "go"}, HasTurn: true}); d != (Decision{}) {
		t.Fatalf("a scout start passes: %+v", d)
	}
}

// act asks for a chat_search and a kv_search; lookmcp, over its high mark, refused the second. The first lookup act
// counts as its recall is free for lookmcp; the ones after it are counted from 1.
func TestTheRecallActAsksForIsFreeForLookMCP(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/lookmcp", "on")
	search := know.Use{Name: "mcp__chatlog__chat_search", Input: json.RawMessage(`{}`), ID: "c1"}
	if d := g.PreToolUse(CallIn{Tool: search.Name, ToolUseID: "c1", Turn: know.Turn{Prompt: "q", Uses: []know.Use{search}}, HasTurn: true, UsedPct: 40}); d != (Decision{}) {
		t.Fatalf("the recall act asks for: no reminder, no refusal: %+v", d)
	}
	searched := know.Turn{Prompt: "q", Uses: []know.Use{search}}
	if d := g.PreToolUse(CallIn{Tool: "mcp__chatlog__kv_search", ToolUseID: "k1", Turn: searched, HasTurn: true, UsedPct: 40}); d.Deny != "" || !strings.Contains(d.Context, "lookup #1") {
		t.Fatalf("the next lookup is #1, the reminder, not refused: %+v", d)
	}
	twice := know.Turn{Prompt: "q", Uses: []know.Use{search, use("mcp__chatlog__kv_search", `{}`)}}
	if d := g.PreToolUse(CallIn{Tool: "mcp__chatlog__chat_get", Turn: twice, HasTurn: true, UsedPct: 40}); !strings.Contains(d.Deny, "lookup #2") {
		t.Fatalf("lookmcp still counts what follows: %+v", d)
	}
	alone := gates(t, "hook/gate/lookmcp", "on")
	if d := alone.PreToolUse(CallIn{Tool: "mcp__chatlog__kv_search", Turn: searched, HasTurn: true, UsedPct: 40}); !strings.Contains(d.Deny, "lookup #2") {
		t.Fatalf("act off: nothing is free: %+v", d)
	}
}

// The turn's mark is an acting call BEFORE this one (review 1): of two acting calls in one assistant message the first
// is searched, the second is not; a call with no id is searched; a call not in the transcript yet comes after all of it.
func TestActAutoRecallMarkCountsOnlyEarlierCalls(t *testing.T) {
	g := gates(t, "hook/gate/act", "on")
	a := know.Use{Name: "Agent", Input: json.RawMessage(`{"description":"one","subagent_type":"general-purpose"}`), ID: "t1"}
	b := know.Use{Name: "Edit", Input: json.RawMessage(`{"file_path":"f","new_string":"two"}`), ID: "t2"}
	for _, order := range [][]know.Use{{a, b}, {b, a}} {
		turn := know.Turn{Prompt: "go", Uses: order}
		call := func(u know.Use, id string) Decision {
			return g.PreToolUse(CallIn{Tool: u.Name, Input: u.Input, Turn: turn, HasTurn: true, ToolUseID: id})
		}
		first, second := order[0], order[1]
		if d := call(first, first.ID); d.Recall != actionText(first.Name, first.Input) || d.Recall == "" {
			t.Errorf("%s first of two: searched: %+v", first.ID, d)
		}
		if d := call(second, second.ID); d != (Decision{}) {
			t.Errorf("%s second of two: the first marks the turn: %+v", second.ID, d)
		}
		if d := call(second, ""); d.Recall == "" {
			t.Errorf("no id: no mark, searched: %+v", d)
		}
		if d := g.PreToolUse(CallIn{Tool: "Write", Input: json.RawMessage(`{"file_path":"g"}`), Turn: turn, HasTurn: true, ToolUseID: "t3"}); d != (Decision{}) {
			t.Errorf("a call not in the transcript yet comes after it all: marked: %+v", d)
		}
	}
}

// Only the pin of a documented limit (review 2, adversary b; the earlier-call rule itself is
// TestActAutoRecallMarkCountsOnlyEarlierCalls): an earlier acting call that never reached act's search (another gate or
// the permission system refused it) still marks the turn: the next acting call is not searched.
func TestActAutoRecallPinsTheLimitARefusedEarlierCallStillMarksTheTurn(t *testing.T) {
	g := gates(t, "hook/gate/act", "on")
	refused := know.Use{Name: "Edit", Input: json.RawMessage(`{"file_path":"f"}`), ID: "t1"} // the wake gate refused it
	if d := g.PreToolUse(CallIn{Tool: "Write", Input: json.RawMessage(`{"file_path":"g"}`), Turn: know.Turn{Prompt: "go", Uses: []know.Use{refused}}, HasTurn: true, ToolUseID: "t2"}); d != (Decision{}) {
		t.Fatalf("the limit as documented: %+v", d)
	}
}

// The free lookup is the turn's first recall only (review 5): after a kv_read (a recall, not a lookup) nothing is free,
// and a prompt act skips frees nothing.
func TestTheFreeLookupIsTheTurnsFirstRecall(t *testing.T) {
	g := gates(t, "hook/gate/act", "on", "hook/gate/act/skip", "^auto tick:", "hook/gate/lookmcp", "on")
	read := know.Turn{Prompt: "q", Uses: []know.Use{use("mcp__chatlog__kv_read", `{}`)}}
	if d := g.PreToolUse(CallIn{Tool: "mcp__chatlog__chat_search", Turn: read, HasTurn: true, UsedPct: 40}); !strings.Contains(d.Context, "lookup #1") {
		t.Errorf("a recall came first: this lookup is counted: %+v", d)
	}
	if d := g.PreToolUse(CallIn{Tool: "mcp__chatlog__chat_search", Turn: know.Turn{Prompt: "auto tick: x"}, HasTurn: true, UsedPct: 40}); !strings.Contains(d.Context, "lookup #1") {
		t.Errorf("a skipped prompt: act needs no recall, nothing is free: %+v", d)
	}
}
