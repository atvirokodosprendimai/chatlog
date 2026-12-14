// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package gate

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The decisions are tested as a table in internal/gate/domain. These tests prove the shell's mapping: the roles, the
// notes and know's turn reach the domain, and its answer comes back as the shell's types.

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

func use(name, input string) know.Use { return know.Use{Name: name, Input: json.RawMessage(input)} }

func bash(c string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": c})
	return b
}

func TestTheShellMapsNotesRolesAndTurnIntoTheDomain(t *testing.T) {
	extra := system.Resolve(system.ResolveIn{Notes: []system.Note{
		{Key: "system/gate_tool_extra", Value: `mcp__.*__pen_write`},
		{Key: "system/gate_bash_extra", Value: `\bpen\s+write\b`},
	}}).Roles
	recalled := know.Turn{Prompt: "fix it", Uses: []know.Use{use("mcp__chatlog__kv_search", `{"query":"x"}`)}}
	scouted := know.Turn{Prompt: "fix it", Uses: []know.Use{use("Task", `{"subagent_type":"helper"}`)}}
	for _, c := range []struct {
		name    string
		roles   system.Roles
		notes   []string
		call    CallIn
		wantDen string // a part of the refusal; "" passes
		wantRec string
		wantCtx string
	}{
		{"act: no recall, autorecall on says what to search", testRoles, []string{"hook/gate/act", "on"},
			CallIn{Tool: "Bash", Input: bash("git commit -m y"), Turn: know.Turn{Prompt: "go"}, HasTurn: true}, "", "git commit -m y", ""},
		{"act: no recall, autorecall off refuses with the roles' text", testRoles, []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"},
			CallIn{Tool: "Edit", Input: json.RawMessage(`{}`), Turn: know.Turn{Prompt: "go"}, HasTurn: true}, "chatlog gate act: recall first", "", ""},
		{"act: a recall in know's turn passes", testRoles, []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"},
			CallIn{Tool: "Edit", Input: json.RawMessage(`{}`), Turn: recalled, HasTurn: true}, "", "", ""},
		{"act: the helper role's agent in know's turn passes", testRoles, []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"},
			CallIn{Tool: "Edit", Input: json.RawMessage(`{}`), Turn: scouted, HasTurn: true}, "", "", ""},
		{"wake: the situations role names the done key", testRoles, []string{"hook/gate/wake", "on"},
			CallIn{Tool: "Edit", Owed: []string{"boot"}, UsedPct: 3}, "write case/boot/done", "", ""},
		{"wake: a global done key is not a change", testRoles, []string{"hook/gate/wake", "on"},
			CallIn{Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"global/case/boot/done":"x"}}`), Owed: []string{"boot"}, UsedPct: 3}, "", "", ""},
		{"wake: the extra tool role is a change", extra, []string{"hook/gate/wake", "on"},
			CallIn{Tool: "mcp__pen__pen_write", Input: json.RawMessage(`{}`), Owed: []string{"boot"}, UsedPct: 3}, "chatlog gate wake", "", ""},
		{"wake: no extra role, the same tool is not", testRoles, []string{"hook/gate/wake", "on"},
			CallIn{Tool: "mcp__pen__pen_write", Input: json.RawMessage(`{}`), Owed: []string{"boot"}, UsedPct: 3}, "", "", ""},
		{"look: the third lookup is the reminder", testRoles, []string{"hook/gate/look", "on"},
			CallIn{Tool: "Bash", Input: bash("grep c"), HasTurn: true, UsedPct: 1,
				Turn: know.Turn{Uses: []know.Use{use("Bash", string(bash("grep a"))), use("Bash", string(bash("grep b")))}}}, "", "", "lookup #3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Parse(ParseIn{KVs: notes(c.notes...), Roles: c.roles})
			if len(p.Bad) > 0 {
				t.Fatalf("bad notes: %v", p.Bad)
			}
			d := p.Gates.PreToolUse(c.call)
			if (c.wantDen == "") != (d.Deny == "") || !strings.Contains(d.Deny, c.wantDen) || d.Recall != c.wantRec || !strings.Contains(d.Context, c.wantCtx) {
				t.Fatalf("got %+v, want deny %q recall %q context %q", d, c.wantDen, c.wantRec, c.wantCtx)
			}
		})
	}
}

func TestTheSeenPortMarksWhatTheGatesSay(t *testing.T) {
	mark := func(s string) string { return s + " [seen 2]" }
	g := Parse(ParseIn{KVs: notes("hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/recall", "on", "hook/gate/look", "on"), Roles: testRoles}).Gates
	deny := g.PreToolUse(CallIn{Tool: "Edit", Input: json.RawMessage(`{}`), Turn: know.Turn{Prompt: "go"}, HasTurn: true, Seen: mark})
	stop := g.Stop(StopIn{Turn: know.Turn{Prompt: "why?"}, HasTurn: true, Seen: mark})
	if !strings.HasSuffix(deny.Deny, " [seen 2]") || !strings.HasSuffix(stop, " [seen 2]") {
		t.Fatalf("deny %q, stop %q", deny.Deny, stop)
	}
}

func TestParseNamesWhatDoesNotRead(t *testing.T) {
	p := Parse(ParseIn{KVs: notes("hook/gate/wake", "on", "hook/gate/wake/below", "x", "hook/gate/nope", "on"), Roles: testRoles})
	for _, k := range []string{"hook/gate/wake/below", "hook/gate/nope"} {
		if !slices.Contains(p.Bad, k) {
			t.Errorf("%s not named in %v", k, p.Bad)
		}
	}
	if p.Gates.Any() {
		t.Errorf("a gate built from half its notes stays off: %v", p.Gates.On())
	}
}

func TestLoosensAddsTheGlobalPrefix(t *testing.T) {
	in := LoosensIn{Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"global/hook/on/pretool/x":"off"}}`), Prefix: "hook/on/", Segments: 2}
	if !Loosens(in) {
		t.Fatal("the global form of an on note set to off loosens")
	}
}

func TestRecalledAndActRecallMapKnowsTurn(t *testing.T) {
	r := ActRecall(testRoles)
	if !slices.Equal(r.Scouts, []string{"helper"}) || r.Recall == nil {
		t.Fatalf("%+v", r)
	}
	if !Recalled(RecalledIn{Turn: know.Turn{Uses: []know.Use{use("Task", `{"subagent_type":"helper"}`)}}, Recall: r.Recall, Scouts: r.Scouts}) {
		t.Fatal("a helper start is a recall")
	}
	if Recalled(RecalledIn{Turn: know.Turn{Uses: []know.Use{use("Read", `{}`)}}, Recall: r.Recall, Scouts: r.Scouts}) {
		t.Fatal("a read is not")
	}
}
