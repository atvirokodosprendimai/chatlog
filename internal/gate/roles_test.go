// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package gate

import (
	"encoding/json"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// madeUp is a setup no user has: its own hooks shelf, situations shelf, agent types and gate texts.
func madeUp() system.Roles {
	return system.Resolve(system.ResolveIn{Notes: []system.Note{
		{Key: "system/hooks", Value: "hk/"},
		{Key: "system/situations", Value: "case/"},
		{Key: "system/gate_helper", Value: "finder"},
		{Key: "system/gate_helpers", Value: "finder reviewer"},
		{Key: "system/text/gate-act", Value: "ACT {off_key} [{scouts}]"},
		{Key: "system/text/gate-wake", Value: "WAKE {owed} {pct} {below} {done_key} {tool} {off_key}"},
		{Key: "system/text/gate-recall", Value: "RECALL {off_key} [{scouts}]"},
		{Key: "system/text/gate-look-note", Value: "NOTE {gate} {n} {scout_key} {off_key} [{scouts}]"},
		{Key: "system/text/gate-look-deny", Value: "DENY {gate} {n} {scout_key} {off_key} [{scouts}]"},
	}}).Roles
}

// TestGatesReadTheirShelfAgentsAndTextsFromTheRoles: the notes' prefix, the agent types that count and pass, the
// situations shelf of the done key and every refusal come from the roles; a zero Roles reads the general defaults.
func TestGatesReadTheirShelfAgentsAndTextsFromTheRoles(t *testing.T) {
	plain := know.Turn{Prompt: "go"}
	ask := know.Turn{Prompt: "why?"}
	finder := json.RawMessage(`{"subagent_type":"finder"}`)
	reviewer := json.RawMessage(`{"subagent_type":"reviewer"}`)
	looked := know.Turn{Prompt: "q", Uses: []know.Use{use("Bash", string(bash("grep a"))), use("Bash", string(bash("grep b")))}}
	looked3 := know.Turn{Prompt: "q", Uses: append(append([]know.Use{}, looked.Uses...), use("Bash", string(bash("grep c"))))}
	type in struct {
		roles system.Roles
		notes []string
		call  CallIn
		stop  *StopIn
	}
	for _, c := range []struct {
		name string
		in   in
		want Decision
		stop string
	}{
		{"made up: act refuses with its text", in{madeUp(), []string{"hk/gate/act", "on", "hk/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Turn: plain, HasTurn: true}, nil},
			Decision{Deny: "ACT hk/gate/act [finder]"}, ""},
		{"made up: the default shelf turns nothing on", in{madeUp(), []string{"hook/gate/act", "on"}, CallIn{Tool: "Edit", Turn: plain, HasTurn: true}, nil},
			Decision{}, ""},
		{"made up: the scout type starts the recall", in{madeUp(), []string{"hk/gate/act", "on", "hk/gate/act/autorecall", "off"}, CallIn{Tool: "Agent", Input: finder, Turn: plain, HasTurn: true}, nil},
			Decision{}, ""},
		{"made up: an agent type of gate_helpers passes", in{madeUp(), []string{"hk/gate/act", "on", "hk/gate/act/autorecall", "off"}, CallIn{Tool: "Agent", Input: reviewer, Turn: plain, HasTurn: true}, nil},
			Decision{}, ""},
		{"made up: wake names the done key under the situations shelf", in{madeUp(), []string{"hk/gate/wake", "on"}, CallIn{Tool: "Edit", Owed: []string{"boot"}, UsedPct: 3}, nil},
			Decision{Deny: "WAKE boot 3 15 case/boot/done Edit hk/gate/wake"}, ""},
		{"made up: writing the done key is not a change", in{madeUp(), []string{"hk/gate/wake", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"case/boot/done":"x"}}`), Owed: []string{"boot"}, UsedPct: 3}, nil},
			Decision{}, ""},
		{"made up: turning the gate off under its shelf passes", in{madeUp(), []string{"hk/gate/act", "on", "hk/gate/act/tool", ".*", "hk/gate/act/autorecall", "off"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"hk/gate/act":"off"}}`), Turn: plain, HasTurn: true}, nil},
			Decision{}, ""},
		{"made up: look's reminder", in{madeUp(), []string{"hk/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("grep c"), Turn: looked, HasTurn: true, UsedPct: 1}, nil},
			Decision{Context: "NOTE look 3 hk/gate/look/scout hk/gate/look [finder]"}, ""},
		{"made up: look's refusal", in{madeUp(), []string{"hk/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("grep d"), Turn: looked3, HasTurn: true, UsedPct: 1}, nil},
			Decision{Deny: "DENY look 4 hk/gate/look/scout hk/gate/look [finder]"}, ""},
		{"made up: recall's block", in{madeUp(), []string{"hk/gate/recall", "on"}, CallIn{}, &StopIn{Turn: ask, HasTurn: true}},
			Decision{}, "RECALL hk/gate/recall [finder]"},
		{"defaults: act refuses with the general text", in{system.Roles{}, []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Turn: plain, HasTurn: true}, nil},
			Decision{Deny: "chatlog gate act: recall first in this turn (search the history and the notes for the subject), then this action (hook/gate/act = off turns this gate off)."}, ""},
		{"defaults: no agent type counts as a recall", in{system.Roles{}, []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Turn: know.Turn{Prompt: "go", Uses: []know.Use{use("Agent", `{"subagent_type":"finder"}`)}}, HasTurn: true}, nil},
			Decision{Deny: "chatlog gate act: recall first in this turn (search the history and the notes for the subject), then this action (hook/gate/act = off turns this gate off)."}, ""},
		{"defaults: wake names the default situations shelf", in{system.Roles{}, []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Owed: []string{"boot"}, UsedPct: 3}, nil},
			Decision{Deny: "chatlog gate wake: the wake is owed (boot; context 3% < 15%): run chatlog wake --dump and read it, then write situation/boot/done (or run chatlog wake done). Reads pass; this Edit call waits for the wake (hook/gate/wake = off turns this gate off)."}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Parse(ParseIn{KVs: notes(c.in.notes...), Roles: c.in.roles})
			if len(p.Bad) > 0 {
				t.Fatalf("bad notes: %v", p.Bad)
			}
			if c.in.stop != nil {
				if got := p.Gates.Stop(*c.in.stop); got != c.stop {
					t.Fatalf("stop %q, want %q", got, c.stop)
				}
				return
			}
			if got := p.Gates.PreToolUse(c.in.call); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestActRecallReadsTheHelperRole: what the hook notes count as a recall agent is the gate_helper role; none by default.
func TestActRecallReadsTheHelperRole(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles system.Roles
		want  string
	}{
		{"made up", madeUp(), "finder"},
		{"defaults", system.Roles{}, ""},
	} {
		got := ActRecall(c.roles)
		s := ""
		if len(got.Scouts) > 0 {
			s = got.Scouts[0]
		}
		if s != c.want || len(got.Scouts) > 1 || got.Recall == nil {
			t.Errorf("%s: %+v, want scout %q", c.name, got, c.want)
		}
	}
}
