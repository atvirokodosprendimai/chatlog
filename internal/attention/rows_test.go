// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import (
	"reflect"
	"testing"
)

// FromRows on made-up rows, offline: {In, Want}.
func TestFromRows(t *testing.T) {
	p := func(text string) Row { return Row{Event: "UserPromptSubmit", Input: text} }
	stop := func(text string) Row { return Row{Event: "Stop", Input: text} }
	call := func(out string) Row { return Row{Event: "PreToolUse", Input: "cmd", Output: out} }
	for _, c := range []struct {
		name string
		In   RowsIn
		Want RowsOut
	}{
		{"no rows", RowsIn{}, RowsOut{}},
		{"prompts count turns", RowsIn{Rows: []Row{p("a"), p("b")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindHis, "b", 2}}, Turn: 2}},
		{"a stop is the turn's answer", RowsIn{Rows: []Row{p("a"), stop("said x")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindSaid, "said x", 1}}, Turn: 1}},
		{"failed beats deny", RowsIn{Rows: []Row{p("a"), call("[failed] [denied by a hook]")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindError, "[failed] [denied by a hook]", 1}}, Turn: 1}},
		{"deny by the classifier's mark and a hook's mark", RowsIn{Rows: []Row{p("a"), call("[refused by chatlog x]"), call("[denied: y]"), call("[denied]")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindDeny, "[refused by chatlog x]", 1}, {KindDeny, "[denied: y]", 1}, {KindDeny, "[denied]", 1}}, Turn: 1}},
		{"a plain output is ignored, even one naming hooks or a refusal", RowsIn{Rows: []Row{p("a"), call("ok, 3 files"), call("internal/hook/hook.go:12"), call("the server refused; denied twice")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}}, Turn: 1}},
		{"an empty stop is skipped", RowsIn{Rows: []Row{p("a"), stop("")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}}, Turn: 1}},
		{"a tool row before the first prompt is turn 0", RowsIn{Rows: []Row{call("[failed] x"), p("a")}},
			RowsOut{Events: []Event{{KindError, "[failed] x", 0}, {KindHis, "a", 1}}, Turn: 1}},
	} {
		if got := FromRows(c.In); !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.Want)
		}
	}
}

// The prompts the harness writes (a subagent's hand-back frame) are machine text: a Skip match adds no KindHis event but
// the prompt still starts its turn; a nil Skip keeps every prompt as the person's.
func TestFromRowsSkipsMachinePrompts(t *testing.T) {
	skip := rx(`^<task-notification>|^\[subagent hand-back\]|^another claude session|^<agent-message|^$`).MatchString
	frame := "[subagent hand-back] The text below is the final report of a made-up helper.\nThe report follows: done"
	p := func(text string) Row { return Row{Event: "UserPromptSubmit", Input: text} }
	rows := []Row{p(frame), p("please keep the widget list short"), p(frame)}
	for _, c := range []struct {
		name string
		In   RowsIn
		Want RowsOut
	}{
		{"frames add no event, all three start a turn", RowsIn{Rows: rows, Skip: skip},
			RowsOut{Events: []Event{{KindHis, "please keep the widget list short", 2}}, Turn: 3}},
		{"a nil Skip keeps every prompt", RowsIn{Rows: rows},
			RowsOut{Events: []Event{{KindHis, frame, 1}, {KindHis, "please keep the widget list short", 2}, {KindHis, frame, 3}}, Turn: 3}},
	} {
		if got := FromRows(c.In); !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.Want)
		}
	}
}
