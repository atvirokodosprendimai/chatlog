// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"slices"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A pop note reads only at stop, with one prefix whose urgent list <prefix>/now still fits the store's key depth once
// {agent} is filled; anything else stays off and is named.
func TestPopNoteParse(t *testing.T) {
	for _, c := range []struct {
		name, event, action string
		on                  bool
	}{
		{"stop, the agent's own list", "stop", "pop task/{agent}", true},
		{"stop, a fixed list, trailing slash dropped", "stop", "pop task/agentx/", true},
		{"stop, three segments: <prefix>/now/<seq> still fits", "stop", "pop a/b/{agent}", true},
		{"stop, four segments: the urgent list would not fit", "stop", "pop a/b/c/{agent}", false},
		{"stop, no prefix", "stop", "pop", false},
		{"stop, two prefixes", "stop", "pop task/a task/b", false},
		{"a tool event has no turn to keep open", "posttool", "pop task/{agent}", false},
		{"a subagent's stop: deferred", "substop", "pop task/{agent}", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Parse(ParseIn{KVs: []store.KV{{Key: "hook/on/" + c.event + "/q", Value: "on"}, {Key: "hook/on/" + c.event + "/q/action", Value: c.action}}})
			on := len(p.Notes) == 1 && p.Notes[0].Action == "pop"
			if on != c.on || on == slices.Contains(p.Bad, "hook/on/"+c.event+"/q/action") {
				t.Fatalf("on %v (want %v), bad %v", on, c.on, p.Bad)
			}
			if on && !slices.Contains([]string{"task/{agent}", "task/agentx", "a/b/{agent}"}, p.Notes[0].Text) {
				t.Fatalf("prefix %q", p.Notes[0].Text)
			}
		})
	}
}

// A pop hit is handed to the hook, never fired by Act and never a block of its own, even after a block.
func TestActHandsPopsToTheHook(t *testing.T) {
	n := Note{Event: "stop", Name: "q", Action: "pop", Text: "task/{agent}"}
	for _, active := range []bool{false, true} {
		out := Act(ActIn{Hits: []Hit{{Note: n}}, StopHookActive: active})
		if len(out.Pops) != 1 || out.Block != "" || len(out.Fired) != 0 {
			t.Fatalf("active %v: %+v", active, out)
		}
	}
}
