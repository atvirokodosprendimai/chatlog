// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"testing"
	"time"
)

// A rag with a window acts on the events of its window, not on the counter's whole total: the join of rag (Part A) and
// window (Part B) reads one count, CountIn, in Act and in the hook's search alike.
func TestARagWithAWindowActsOnTheWindowedCount(t *testing.T) {
	n := notes(t, "hook/on/posttool/failrag", "on", "hook/on/posttool/failrag/err", "yes", "hook/on/posttool/failrag/key", "similar",
		"hook/on/posttool/failrag/counter", "failsim", "hook/on/posttool/failrag/window", "1h", "hook/on/posttool/failrag/count", "4",
		"hook/on/posttool/failrag/action", "rag known/", "hook/on/posttool/failrag/miss", "you keep failing here ({count} times)")
	m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: json.RawMessage(`{"command":"go test ./x"}`), Result: "bind: invalid argument",
		Failed: true, Session: "s1", Notes: n})
	if len(m.Hits) != 1 || len(m.Windows) != 1 {
		t.Fatalf("hits %d windows %v", len(m.Hits), m.Windows)
	}
	h, w := m.Hits[0], m.Windows[0]
	if w != (Read{Key: h.Key, Window: time.Hour}) {
		t.Fatalf("window read %+v", w)
	}
	total := map[string]int64{h.Key: 9} // nine in the session, only three in the last hour
	if h.Acts(total, map[Read]int64{w: 3}, nil) {
		t.Fatal("acted on the whole total 9 though the window holds 3")
	}
	if !h.Acts(total, map[Read]int64{w: 4}, nil) {
		t.Fatal("did not act at 4 in the window")
	}
	got := Act(ActIn{Hits: m.Hits, Counts: total, Windowed: map[Read]int64{w: 4}, Found: map[string][]Found{"failrag": nil}})
	if got.Context != "you keep failing here (4 times)" {
		t.Fatalf("context %q", got.Context)
	}
	if got := Act(ActIn{Hits: m.Hits, Counts: total, Windowed: map[Read]int64{w: 3}, Found: map[string][]Found{"failrag": nil}}); got.Context != "" || len(got.Fired) != 0 {
		t.Fatalf("below the window's count: %+v", got)
	}
}
