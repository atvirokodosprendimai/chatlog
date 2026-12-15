// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
)

// An attention note (docs/hooks.md, "attention"): every name below is made up.
func TestParseReadsAnAttentionNoteAtPromptAndStop(t *testing.T) {
	for _, c := range []struct {
		name    string
		pairs   []string
		on, bad []string
		mode    string
	}{
		{"at prompt", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention"}, []string{"prompt/a"}, nil, ""},
		{"at stop, log by default", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention"}, []string{"stop/a"}, nil, "log"},
		{"at stop, block", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/mode", "block"}, []string{"stop/a"}, nil, "block"},
		{"a mode word it does not know", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/mode", "loud"}, nil, []string{"hook/on/stop/a/mode"}, ""},
		{"mode at prompt", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention", "hook/on/prompt/a/mode", "log"}, nil, []string{"hook/on/prompt/a/mode"}, ""},
		{"mode on a say", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "say x", "hook/on/stop/a/mode", "block"}, nil, []string{"hook/on/stop/a/mode"}, ""},
		{"attention with a text", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention x"}, nil, []string{"hook/on/prompt/a/action"}, ""},
		{"attention at pretool", []string{"hook/on/pretool/a", "on", "hook/on/pretool/a/action", "attention"}, nil, []string{"hook/on/pretool/a/action"}, ""},
		{"attention with a count", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention", "hook/on/prompt/a/count", "2"}, nil, []string{"hook/on/prompt/a/action"}, ""},
		{"attention with a when", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/when", "w"}, nil, []string{"hook/on/stop/a/action"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: kvs(c.pairs...)})
			if !slices.Equal(names(got.Notes), c.on) || !slices.Equal(got.Bad, c.bad) {
				t.Fatalf("on %v bad %v, want on %v bad %v", names(got.Notes), got.Bad, c.on, c.bad)
			}
			if len(got.Notes) == 1 && got.Notes[0].Mode != c.mode {
				t.Fatalf("mode %q, want %q", got.Notes[0].Mode, c.mode)
			}
		})
	}
}

// Act on an attention hit: the lines said at a prompt; at stop the answer checked, logged or blocked by mode, once.
func TestActOnAnAttentionHit(t *testing.T) {
	lines := &attention.LinesOut{Attention: "attention: 80 p1", Neglected: "neglected: 80 p1 (3)", Top: []attention.Item{{Name: "p1", Weight: 80, Turns: 3}}}
	prompt := []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention"}
	stopNote := func(mode string) []string {
		return []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/mode", mode}
	}
	for _, c := range []struct {
		name          string
		pairs         []string
		event, answer string
		lines         *attention.LinesOut
		active        bool
		say, block    string // substrings; "" none
		action        string // the Fired row's action, "" no row
		count         int64
	}{
		{"prompt says the lines", prompt, "prompt", "", lines, false, "attention: 80 p1\nneglected: 80 p1 (3)", "", "attention", 1},
		{"no lines read: nothing", prompt, "prompt", "", nil, false, "", "", "", 0},
		{"stop with the lines passes", stopNote("block"), "stop", "attention: 80 p1", lines, false, "", "", "attention", 0},
		{"stop without them, log", stopNote("log"), "stop", "p1 only", lines, false, "", "", "attention-miss", 1},
		{"stop without them, block", stopNote("block"), "stop", "nothing", lines, false, "", "attention lines missing or wrong: attention:, p1. Expected:\nattention: 80 p1\nneglected: 80 p1 (3)", "block", 2},
		{"stop already blocked", stopNote("block"), "stop", "nothing", lines, true, "", "", "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := Match(MatchIn{Event: c.event, Answer: c.answer, Session: "s1", Notes: notes(t, c.pairs...)})
			if len(m.Keys) != 0 {
				t.Fatalf("an attention note reads no counter: %v", m.Keys)
			}
			a := Act(ActIn{Hits: m.Hits, Attention: c.lines, Answer: c.answer, StopHookActive: c.active})
			if c.say == "" && a.Context != "" || c.say != "" && !strings.Contains(a.Context, c.say) {
				t.Fatalf("context %q, want %q", a.Context, c.say)
			}
			if c.block == "" && a.Block != "" || c.block != "" && !strings.Contains(a.Block, c.block) {
				t.Fatalf("block %q, want %q", a.Block, c.block)
			}
			switch {
			case c.action == "" && len(a.Fired) != 0:
				t.Fatalf("rows %v, want none", a.Fired)
			case c.action != "" && (len(a.Fired) != 1 || a.Fired[0].Action != c.action || a.Fired[0].Count != c.count):
				t.Fatalf("rows %v, want one %s count %d", a.Fired, c.action, c.count)
			}
		})
	}
}
