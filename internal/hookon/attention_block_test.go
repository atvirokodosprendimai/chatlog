// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
)

// Two attention notes in mode block at one stop: the first by name gives the one reason, the other is logged.
func TestTwoAttentionBlockNotesGiveOneReason(t *testing.T) {
	lines := &attention.LinesOut{Attention: "attention: 80 p1", Neglected: "neglected: 80 p1 (3)", Top: []attention.Item{{Name: "p1", Weight: 80, Turns: 3}}}
	var pairs []string
	for _, n := range []string{"a", "b"} {
		pairs = append(pairs, "hook/on/stop/"+n, "on", "hook/on/stop/"+n+"/action", "attention", "hook/on/stop/"+n+"/mode", "block")
	}
	m := Match(MatchIn{Event: "stop", Answer: "nothing", Session: "s1", Notes: notes(t, pairs...)})
	a := Act(ActIn{Hits: m.Hits, Attention: lines, Answer: "nothing"})
	if !strings.HasPrefix(a.Block, "chatlog hook/on/stop/a: ") || len(a.Fired) != 2 || a.Fired[0].Action != "block" || a.Fired[1].Action != "attention-miss" {
		t.Fatalf("block %q rows %+v", a.Block, a.Fired)
	}
}
