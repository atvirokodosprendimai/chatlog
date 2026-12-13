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
		{"a stop attends at its turn", RowsIn{Rows: []Row{p("a"), stop("said x")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindSaid, "said x", 1}}, Turn: 1}},
		{"failed beats deny", RowsIn{Rows: []Row{p("a"), call("[failed] hook refused it")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindError, "[failed] hook refused it", 1}}, Turn: 1}},
		{"deny by refused, denied, hook in any case", RowsIn{Rows: []Row{p("a"), call("[REFUSED by x]"), call("[Denied: y]"), call("a Hook said no")}},
			RowsOut{Events: []Event{{KindHis, "a", 1}, {KindDeny, "[REFUSED by x]", 1}, {KindDeny, "[Denied: y]", 1}, {KindDeny, "a Hook said no", 1}}, Turn: 1}},
		{"a plain output is ignored", RowsIn{Rows: []Row{p("a"), call("ok, 3 files")}},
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
