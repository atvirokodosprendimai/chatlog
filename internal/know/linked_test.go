// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func TestLinkedValuesPrintsTheKnowledgeOnceAndCapsTheRest(t *testing.T) {
	s := Shelves{roles(t, "knowledge", "rule-q/ lesson-q/ fact-q/", "tools", "tool-q/")}
	rows := []store.KV{
		{Key: "global/rule-q/a", Value: "ra"},
		{Key: "legend-q/x", Value: "a legend"},
		{Key: "lesson-q/b", Value: "lb", Body: strings.Repeat("é", LinkedBodyMax)},
		{Key: "case-q/other", Value: "a situation"},
		{Key: "tool-q/c", Value: "tc"},
		{Key: "fact-q/d", Value: strings.Repeat("x", 9000)},
	}
	seen := map[string]bool{KeyMark(rows[4]): true}
	got := s.LinkedValues(LinkedIn{Rows: rows, Seen: seen, Cap: 8192})
	if !strings.Contains(got.Text, "global/rule-q/a: ra") || strings.Contains(got.Text, "a legend") || strings.Contains(got.Text, "a situation") || strings.Contains(got.Text, "tool-q/c: tc") {
		t.Fatalf("the knowledge and tools shelves and their global/ forms, not seen ones: %q", got.Text)
	}
	if !strings.Contains(got.Text, "[body cut: kv_read lesson-q/b full 1]") {
		t.Fatalf("a long body is cut with its call: %q", got.Text)
	}
	if len(got.Left) != 1 || got.Left[0] != "fact-q/d" || !strings.Contains(got.Text, `kv_read keys ["fact-q/d"] full 1`) {
		t.Fatalf("the cap names what it left: %+v %q", got.Left, got.Text)
	}
	if len(got.Printed) != 2 || got.Printed[0] != KeyMark(rows[0]) || got.Printed[1] != KeyMark(rows[2]) {
		t.Fatalf("only the printed are recorded: %v", got.Printed)
	}
	changed := rows[4]
	changed.Value = "tc2"
	if KeyMark(changed) == KeyMark(rows[4]) || s.LinkedValues(LinkedIn{Rows: []store.KV{changed}, Seen: seen, Cap: 8192}).Text == "" {
		t.Fatal("a changed value is a new mark, printed again")
	}
	if got := s.LinkedValues(LinkedIn{Rows: rows[3:4], Cap: 8192}); got.Text != "" {
		t.Fatalf("nothing to print: no block: %q", got.Text)
	}
}
