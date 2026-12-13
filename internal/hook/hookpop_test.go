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

// A block note's reason wins: the pop says nothing and records no mark. (The session's last mark may then be one of an
// earlier turn; a stop after this block re-blocks only when a cursor is past that mark, so it stays finite.)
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

// A Stop gate's reason wins over the pop too: the gate's block makes every note's stop one "already blocked", and the
// pop alone would compare cursors then; it says nothing and records no mark.
func TestHookPopYieldsToTheRecallGate(t *testing.T) {
	r := newRig(t)
	r.d.Project = "unknown"
	r.kv("hook/gate/recall", "on", "hook/on/stop/pop", "on", "hook/on/stop/pop/action", "pop task/{agent}")
	q := kvq.Queue{Store: r.d.Store, Now: r.d.Now}
	for _, step := range []string{"write the parser", "test the parser"} {
		if _, err := q.Do(own("unknown"), kvq.Request{Op: "push", Project: "unknown", Prefix: "task/agentx", Item: step}); err != nil {
			t.Fatal(err)
		}
	}
	tp := r.transcript(`{"type":"user","message":{"role":"user","content":"why did it fail?"}}`, editLine)
	stop := fmt.Sprintf(`{"session_id":"s1","cwd":"/work/fix/agentx","transcript_path":%q}`, tp)
	// a pop block first, so the session holds a mark a moved cursor would pass
	r.kv("hook/gate/recall", "off")
	if got := r.raw("Stop", stop); !strings.Contains(got, "next 1/2 of task/agentx") {
		t.Fatalf("no gate: the pop blocks: %s", got)
	}
	r.kv("hook/gate/recall", "on")
	if _, err := q.Do(own("unknown"), kvq.Request{Op: "ack", Project: "unknown", Prefix: "task/agentx", Cursor: "agentx", Seq: 1}); err != nil {
		t.Fatal(err)
	}
	got := r.raw("Stop", stop)
	if !strings.Contains(got, `"reason":"chatlog gate recall:`) || strings.Contains(got, "task/agentx") {
		t.Fatalf("the gate's reason alone: %s", got)
	}
	marks := 0
	for _, e := range r.events() {
		if e.Event == EventHookOnPop {
			marks++
		}
	}
	if marks != 1 {
		t.Fatalf("the gate's block writes no mark: %d marks, want 1", marks)
	}
}

// The agent is the last element of the event's directory; a directory that names no agent the queue takes passes
// silently, and a trailing slash names the same agent.
func TestHookPopAgentFromTheCwd(t *testing.T) {
	r := newRig(t)
	r.d.Project = "unknown"
	r.kv("hook/on/stop/pop", "on", "hook/on/stop/pop/action", "pop task/{agent}")
	q := kvq.Queue{Store: r.d.Store, Now: r.d.Now}
	if _, err := q.Do(own("unknown"), kvq.Request{Op: "push", Project: "unknown", Prefix: "task/agentx", Item: "write the parser"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cwd   string
		block bool
	}{
		{"", false},
		{"/", false},
		{"/work/fix/agent x", false},
		{"/work/fix/agentx/", true},
		{"/work/fix/agentx", true},
	} {
		got := r.raw("Stop", fmt.Sprintf(`{"session_id":%q,"cwd":%q}`, "s-"+strings.ReplaceAll(c.cwd, "/", "-"), c.cwd))
		if c.block != strings.Contains(got, "next 1/1 of task/agentx: write the parser") || !c.block && got != "" {
			t.Fatalf("cwd %q: want block %v, got %s", c.cwd, c.block, got)
		}
	}
}
