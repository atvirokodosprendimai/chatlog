// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/stopkind"
)

// kindOf: nil stays nil; the reason is the domain's only when the verdict blocks; the count always.
func TestKindOfTranslatesTheVerdict(t *testing.T) {
	for _, c := range []struct {
		name string
		in   *stopkind.Out
		want *domain.Kind
	}{
		{"not judged", nil, nil},
		{"a pass", &stopkind.Out{}, &domain.Kind{}},
		{"a block", &stopkind.Out{Block: true, Reason: "answer blocks: block 1: no kind", Count: 2}, &domain.Kind{Reason: "answer blocks: block 1: no kind", Count: 2}},
		{"a reason without a block is not carried", &stopkind.Out{Reason: "stale", Count: 1}, &domain.Kind{Count: 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := kindOf(c.in)
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// A kind note through Match and Act (docs/hooks.md, "kind"): no counter key; log records, block refuses once.
func TestActOnAKindHit(t *testing.T) {
	verdict := &stopkind.Out{Block: true, Reason: "answer blocks: block 1: no kind", Count: 1}
	note := func(mode string) []string {
		return []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/mode", mode}
	}
	for _, c := range []struct {
		name   string
		mode   string
		kind   *stopkind.Out
		active bool
		block  string
		action string // the Fired row's action, "" no row
		count  int64
	}{
		{"not judged: nothing", "block", nil, false, "", "", 0},
		{"a pass", "block", &stopkind.Out{}, false, "", "kind", 0},
		{"log", "log", verdict, false, "", "kind-miss", 1},
		{"block", "block", verdict, false, "chatlog hook/on/stop/a: answer blocks: block 1: no kind", "block", 1},
		{"already blocked", "block", verdict, true, "", "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := Match(MatchIn{Event: "stop", Session: "s1", Notes: notes(t, note(c.mode)...)})
			if len(m.Keys) != 0 {
				t.Fatalf("a kind note reads no counter: %v", m.Keys)
			}
			a := Act(ActIn{Hits: m.Hits, Kind: c.kind, StopHookActive: c.active})
			if a.Block != c.block {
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
