// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"reflect"
	"strconv"
	"testing"
)

func TestPop(t *testing.T) {
	plan3 := []PopItem{{Seq: 1, Item: "write the parser"}, {Seq: 2, Item: "test the parser"}, {Seq: 3, Item: "write the docs"}}
	gaps := []PopItem{{Seq: 3, Item: "write the parser"}, {Seq: 5, Item: "test the parser"}, {Seq: 8, Item: "write the docs"}}
	urgent := []PopItem{{Seq: 4, Item: "fix the build"}}
	planText := func(pos, n, seq int, item string) string {
		return "next " + strconv.Itoa(pos) + "/" + strconv.Itoa(n) + " of task/agentx: " + item +
			" (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=" + strconv.Itoa(seq) + ")"
	}
	urgentText := "urgent first, task/agentx/now: fix the build (done: kv_queue op=ack prefix=task/agentx/now cursor=agentx seq=4)"
	rows := []struct {
		name string
		in   PopIn
		want PopOut
	}{
		{"empty lists pass",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx"}, Urgent: PopList{Prefix: "task/agentx/now"}},
			PopOut{}},
		{"one unacked plan item blocks with its text",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: plan3[:1]}, Urgent: PopList{Prefix: "task/agentx/now"}},
			PopOut{Block: true, Text: planText(1, 1, 1, "write the parser"), Mark: PopMark{Prefix: "task/agentx"}}},
		{"urgent unacked comes before the plan",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: plan3}, Urgent: PopList{Prefix: "task/agentx/now", Items: urgent, Cursor: 2}},
			PopOut{Block: true, Text: urgentText, Mark: PopMark{Prefix: "task/agentx", Urgent: 2}}},
		{"all acked pass",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: plan3, Cursor: 3}, Urgent: PopList{Prefix: "task/agentx/now", Items: urgent, Cursor: 4}},
			PopOut{}},
		{"second item next",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: plan3, Cursor: 1}, Urgent: PopList{Prefix: "task/agentx/now"}},
			PopOut{Block: true, Text: planText(2, 3, 2, "test the parser"), Mark: PopMark{Prefix: "task/agentx", Plan: 1}}},
		{"stop active with no mark passes",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: plan3, Cursor: 1}, Urgent: PopList{Prefix: "task/agentx/now"}, StopActive: true},
			PopOut{}},
		{"stop active with the cursors of the mark passes",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: gaps, Cursor: 3}, Urgent: PopList{Prefix: "task/agentx/now", Items: urgent, Cursor: 4}, StopActive: true,
				Last: &PopMark{Prefix: "task/agentx", Plan: 3, Urgent: 4}},
			PopOut{}},
		{"stop active and the plan cursor moved blocks",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: gaps, Cursor: 3}, Urgent: PopList{Prefix: "task/agentx/now"}, StopActive: true,
				Last: &PopMark{Prefix: "task/agentx", Plan: 0, Urgent: 0}},
			PopOut{Block: true, Text: planText(2, 3, 5, "test the parser"), Mark: PopMark{Prefix: "task/agentx", Plan: 3}}},
		{"stop active and the urgent cursor moved blocks",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: gaps, Cursor: 3}, Urgent: PopList{Prefix: "task/agentx/now", Items: urgent, Cursor: 1}, StopActive: true,
				Last: &PopMark{Prefix: "task/agentx", Plan: 3, Urgent: 0}},
			PopOut{Block: true, Text: urgentText, Mark: PopMark{Prefix: "task/agentx", Plan: 3, Urgent: 1}}},
		{"mark of another prefix passes",
			PopIn{Reader: "agentx", Plan: PopList{Prefix: "task/agentx", Items: gaps, Cursor: 3}, Urgent: PopList{Prefix: "task/agentx/now"}, StopActive: true,
				Last: &PopMark{Prefix: "task/agenty", Plan: 0, Urgent: 0}},
			PopOut{}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := Pop(r.in); !reflect.DeepEqual(got, r.want) {
				t.Errorf("Pop:\n got  %#v\n want %#v", got, r.want)
			}
		})
	}
}

func TestParseMark(t *testing.T) {
	m := PopMark{Prefix: "task/agentx", Plan: 3, Urgent: 1}
	s := m.String()
	if s != "task/agentx plan=3 now=1" {
		t.Errorf("String = %q", s)
	}
	if got, ok := ParseMark(s); !ok || got != m {
		t.Errorf("ParseMark(%q) = %#v, %v; want %#v, true", s, got, ok, m)
	}
	for _, bad := range []string{"", "task/agentx plan=3", "task/agentx plan=a now=0", "task/agentx plan=-1 now=0"} {
		if got, ok := ParseMark(bad); ok {
			t.Errorf("ParseMark(%q) = %#v, true; want false", bad, got)
		}
	}
}
