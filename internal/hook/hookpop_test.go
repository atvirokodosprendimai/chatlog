// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
)

// A pop note at stop through the real Stop entry (docs/hooks.md, "pop PREFIX"), on a scratch store: the agent's plan
// and its urgent list are pushed, the agent acks steps, and each stop says the next one until none is left. The agent
// is the last element of the event's cwd. Every name below is made up.
func TestHookPopBlocksWithTheNextStepUntilTheQueueIsAcked(t *testing.T) {
	r := newRig(t)
	r.d.Project = "unknown"
	r.kv("hook/on/stop/pop", "on", "hook/on/stop/pop/action", "pop task/{agent}")
	q := kvq.Queue{Store: r.d.Store, Now: r.d.Now}
	do := func(req kvq.Request) {
		t.Helper()
		req.Project = "unknown"
		if _, err := q.Do(own("unknown"), req); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []string{"write the parser", "test the parser", "ship it"} {
		do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: step})
	}
	stop := func(cwd string, active bool) string {
		t.Helper()
		return r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","cwd":%q,"stop_hook_active":%v}`, cwd, active))
	}
	const cwd = "/work/fix/agentx"
	block := func(text string) string {
		return `"decision":"block","reason":"chatlog hook/on/stop/pop: ` + text + `"`
	}
	ack := func(prefix string, seq int) {
		do(kvq.Request{Op: "ack", Prefix: prefix, Cursor: "agentx", Seq: seq})
	}
	steps := []struct {
		name   string
		before func()
		cwd    string
		active bool
		want   string // a block's decision and reason, "" the stop passes
	}{
		{"the first stop of a turn: the first step", nil, cwd, false,
			block("next 1/3 of task/agentx: write the parser (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=1)")},
		{"stop_hook_active, no ack since the block: passes (once, as every block)", nil, cwd, true, ""},
		{"step 1 acked: the cursor moved, so it blocks again with step 2", func() { ack("task/agentx", 1) }, cwd, true,
			block("next 2/3 of task/agentx: test the parser (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=2)")},
		{"urgent work pushed but nothing acked since the block: passes", func() {
			do(kvq.Request{Op: "push", Prefix: "task/agentx/now", Item: "fix the red test"})
		}, cwd, true, ""},
		{"a new turn: the urgent item comes before the plan", nil, cwd, false,
			block("urgent first, task/agentx/now: fix the red test (done: kv_queue op=ack prefix=task/agentx/now cursor=agentx seq=1)")},
		{"the urgent item acked: back to the plan", func() { ack("task/agentx/now", 1) }, cwd, true,
			block("next 2/3 of task/agentx: test the parser (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=2)")},
		{"another agent's directory has no queue: passes", nil, "/work/fix/agenty", false, ""},
		{"every step acked: the turn ends", func() { ack("task/agentx", 3) }, cwd, true, ""},
		{"every step acked, a new turn: the turn ends", nil, cwd, false, ""},
	}
	for _, s := range steps {
		if s.before != nil {
			s.before()
		}
		got := stop(s.cwd, s.active)
		if s.want == "" && got != "" || s.want != "" && !strings.Contains(got, s.want) {
			t.Fatalf("%s:\n got %s\nwant %s", s.name, got, s.want)
		}
	}
	marks := 0
	for _, e := range r.events() {
		if e.Event == EventHookOnPop {
			marks++
			if e.Tool != "stop/pop" {
				t.Fatalf("a mark row names its note: %+v", e)
			}
		}
	}
	if marks != 4 {
		t.Fatalf("one mark row per pop block: %d, want 4", marks)
	}
}

// A Stop gate's or a block note's reason wins: the pop says nothing and records no mark, so the next stop after that
// block compares its cursors with the pop's own last block, not with one it never gave.
func TestHookPopYieldsToABlockNote(t *testing.T) {
	r := newRig(t)
	r.d.Project = "unknown"
	r.kv("hook/on/stop/pop", "on", "hook/on/stop/pop/action", "pop task/{agent}",
		"hook/on/stop/any", "on", "hook/on/stop/any/action", "block a note's reason")
	q := kvq.Queue{Store: r.d.Store, Now: r.d.Now}
	if _, err := q.Do(own("unknown"), kvq.Request{Op: "push", Project: "unknown", Prefix: "task/agentx", Item: "write the parser"}); err != nil {
		t.Fatal(err)
	}
	got := r.raw("Stop", `{"session_id":"s1","cwd":"/work/fix/agentx"}`)
	if !strings.Contains(got, `"reason":"chatlog hook/on/stop/any: a note's reason`) || strings.Contains(got, "write the parser") {
		t.Fatalf("the note's reason alone: %s", got)
	}
	for _, e := range r.events() {
		if e.Event == EventHookOnPop {
			t.Fatalf("no mark when the pop did not block: %+v", e)
		}
	}
}
