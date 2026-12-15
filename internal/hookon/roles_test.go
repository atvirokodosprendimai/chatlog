// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// madeUp is a setup no user has: hook notes under hk/, a finder agent that counts as a recall.
var madeUp = system.Resolve(system.ResolveIn{Notes: []system.Note{
	{Key: "system/hooks", Value: "hk/"},
	{Key: "system/gate_helper", Value: "finder"},
}}).Roles

// TestHookNotesReadTheirShelfFromTheRoles: the notes' prefix, the deny's name, the shelf a bare rag leaves out and the
// agent type a deny lets go after all come from the roles; a zero Roles reads the defaults.
func TestHookNotesReadTheirShelfFromTheRoles(t *testing.T) {
	notes := kvs("hk/on/pretool/d", "on", "hk/on/pretool/d/key", "none", "hk/on/pretool/d/action", "deny stop",
		"hook/on/pretool/e", "on", "hook/on/pretool/e/action", "deny other")
	call := json.RawMessage(`{"command":"x"}`)
	for _, c := range []struct {
		name  string
		roles system.Roles
		uses  []know.Use
		on    []string
		deny  string
	}{
		{"made up: its shelf, its name in the deny", madeUp, []know.Use{{Name: "Bash", Input: call}}, []string{"pretool/d"}, "chatlog hk/on/pretool/d: stop"},
		{"made up: a finder after the call lets it go", madeUp, []know.Use{{Name: "Bash", Input: call}, {Name: "Agent", Input: json.RawMessage(`{"subagent_type":"finder"}`)}}, []string{"pretool/d"}, ""},
		{"defaults: the default shelf", system.Roles{}, []know.Use{{Name: "Bash", Input: call}}, []string{"pretool/e"}, "chatlog hook/on/pretool/e: other"},
		{"defaults: no agent type lets it go", system.Roles{}, []know.Use{{Name: "Bash", Input: call}, {Name: "Agent", Input: json.RawMessage(`{"subagent_type":"finder"}`)}}, []string{"pretool/e"}, "chatlog hook/on/pretool/e: other"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Parse(ParseIn{KVs: notes, Roles: c.roles})
			if got := names(p.Notes); !slices.Equal(got, c.on) {
				t.Fatalf("on %v, want %v", got, c.on)
			}
			m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: call, Session: "s1", Notes: p.Notes, Roles: c.roles})
			got := Act(ActIn{Hits: m.Hits, Turn: know.Turn{Prompt: "go", Uses: c.uses}, HasTurn: true, ToolUseID: "this", Roles: c.roles})
			if got.Deny != c.deny {
				t.Fatalf("deny %q, want %q", got.Deny, c.deny)
			}
		})
	}
	found := []Found{fnd("hk/on/x", 0.9, ""), fnd("hook/on/y", 0.9, ""), fnd("counter/z", 0.9, ""), fnd("note/a", 0.8, "")}
	for _, c := range []struct {
		name  string
		roles system.Roles
		want  []string
	}{
		{"made up: a bare rag leaves its hook notes out", madeUp, []string{"hook/on/y", "note/a"}},
		{"defaults: a bare rag leaves hook/ out", system.Roles{}, []string{"hk/on/x", "note/a"}},
	} {
		if got := Pick(found, nil, 0.5, c.roles); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if !empty(Match(MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_write", Input: json.RawMessage(`{"set":{"hk/on/pretool/d":"off"}}`), Session: "s1",
		Notes: Parse(ParseIn{KVs: notes, Roles: madeUp}).Notes, Roles: madeUp})) {
		t.Error("made up: a write that turns a note off under its shelf is never denied")
	}
}

func empty(m MatchOut) bool { return len(m.Hits) == 0 }
