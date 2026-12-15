// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
)

// popRig is a scratch store with a pop note (and the extra notes given), the agent named "agentx" as the hook's
// environment names it, and do runs one queue op in the hook's project. Every name is made up.
func popRig(t *testing.T, extra ...string) (*rig, func(kvq.Request)) {
	t.Helper()
	r := newRig(t)
	r.d.Project, r.d.Agent = "unknown", "agentx"
	r.kv(append([]string{"hook/on/stop/pop", "on", "hook/on/stop/pop/action", "pop task/{agent}"}, extra...)...)
	q := kvq.Queue{Store: r.d.Store, Now: r.d.Now}
	return r, func(req kvq.Request) {
		t.Helper()
		req.Project = "unknown"
		if _, err := q.Do(own("unknown"), req); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *rig) popStop(session string, active bool) string {
	r.t.Helper()
	return r.raw("Stop", fmt.Sprintf(`{"session_id":%q,"cwd":"/work/anywhere","stop_hook_active":%v}`, session, active))
}

func (r *rig) popPrompt(session string) {
	r.t.Helper()
	r.raw("UserPromptSubmit", fmt.Sprintf(`{"session_id":%q,"cwd":"/work/anywhere","prompt":"go on"}`, session))
}

func (r *rig) popMarks() int {
	n := 0
	for _, e := range r.events() {
		if e.Event == EventHookOnPop {
			n++
			if e.Tool != "stop/pop" {
				r.t.Fatalf("a mark row names its note: %+v", e)
			}
		}
	}
	return n
}

func popBlock(text string) string {
	return `"decision":"block","reason":"chatlog hook/on/stop/pop: ` + text + `"`
}

// A pop note at stop through the real Stop entry (docs/hooks.md, "pop PREFIX"): the agent's plan and its urgent list
// are pushed, the agent acks steps, and each stop says the next one until none is left.
func TestHookPopBlocksWithTheNextStepUntilTheQueueIsAcked(t *testing.T) {
	r, do := popRig(t)
	for _, step := range []string{"write the parser", "test the parser", "ship it"} {
		do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: step})
	}
	ack := func(prefix string, seq int) func() {
		return func() { do(kvq.Request{Op: "ack", Prefix: prefix, Cursor: "agentx", Seq: seq}) }
	}
	steps := []struct {
		name   string
		before func()
		active bool
		want   string // a block's decision and reason, "" the stop passes
	}{
		{"the first stop of a turn: the first step", nil, false,
			popBlock("next 1/3 of task/agentx: write the parser (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=1)")},
		{"stop_hook_active, nothing moved since the pop's block: passes", nil, true, ""},
		{"step 1 acked: the cursor moved, so it blocks again with step 2", ack("task/agentx", 1), true,
			popBlock("next 2/3 of task/agentx: test the parser (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=2)")},
		{"urgent work pushed after the block, no ack: it blocks at once (urgent never waits a turn)", func() {
			do(kvq.Request{Op: "push", Prefix: "task/agentx/now", Item: "fix the red test"})
		}, true, popBlock("urgent first, task/agentx/now: fix the red test (done: kv_queue op=ack prefix=task/agentx/now cursor=agentx seq=1)")},
		{"stop_hook_active again, nothing moved: passes", nil, true, ""},
		{"the urgent item acked: back to the plan", ack("task/agentx/now", 1), true,
			popBlock("next 2/3 of task/agentx: test the parser (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=2)")},
		{"every step acked: the turn ends", ack("task/agentx", 3), true, ""},
		{"every step acked, a new turn: the turn ends", nil, false, ""},
	}
	for _, s := range steps {
		if s.before != nil {
			s.before()
		}
		got := r.popStop("s1", s.active)
		if s.want == "" && got != "" || s.want != "" && !strings.Contains(got, s.want) {
			t.Fatalf("%s:\n got %s\nwant %s", s.name, got, s.want)
		}
	}
	if n := r.popMarks(); n != 4 {
		t.Fatalf("one mark row per pop block: %d, want 4", n)
	}
}

// G1: another block (a block note) wins the first stop and the pop yields, writing no mark; the stop after it comes
// with stop_hook_active, and the pop then has no block of its own in this turn: it blocks, once.
func TestHookPopBlocksAfterYieldingToABlockNote(t *testing.T) {
	r, do := popRig(t, "hook/on/stop/any", "on", "hook/on/stop/any/action", "block a note's reason")
	do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: "one"})
	do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: "two"})
	if got := r.popStop("s1", false); !strings.Contains(got, `"reason":"chatlog hook/on/stop/any: a note's reason`) || strings.Contains(got, "task/agentx") {
		t.Fatalf("the note's reason alone: %s", got)
	}
	if n := r.popMarks(); n != 0 {
		t.Fatalf("no mark when the pop yielded: %d", n)
	}
	if got := r.popStop("s1", true); !strings.Contains(got, popBlock("next 1/2 of task/agentx: one (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=1)")) {
		t.Fatalf("the turn ends with 2 steps left: %s", got)
	}
	if got := r.popStop("s1", true); got != "" {
		t.Fatalf("its own block, nothing moved: passes: %s", got)
	}
}

// G1 across turns: a mark of an earlier turn never stands for this turn's block. Turn 1 blocks (a mark at cursor 0);
// in turn 2 a note wins the first stop; the stop after it must still pop, though the cursors equal turn 1's mark.
func TestHookPopReadsOnlyThisTurnsMark(t *testing.T) {
	r, do := popRig(t)
	do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: "one"})
	r.popPrompt("s1")
	if got := r.popStop("s1", false); !strings.Contains(got, popBlock("next 1/1 of task/agentx: one (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=1)")) {
		t.Fatalf("turn 1 blocks: %s", got)
	}
	r.popPrompt("s1")
	r.kv("hook/on/stop/any", "on", "hook/on/stop/any/action", "block a note's reason")
	if got := r.popStop("s1", false); !strings.Contains(got, "a note's reason") {
		t.Fatalf("turn 2: the note wins: %s", got)
	}
	if got := r.popStop("s1", true); !strings.Contains(got, popBlock("next 1/1 of task/agentx: one (done: kv_queue op=ack prefix=task/agentx cursor=agentx seq=1)")) {
		t.Fatalf("turn 2 after the note: the pop blocks, the earlier turn's mark is not this turn's: %s", got)
	}
}

// A Stop gate's reason wins over the pop too: the pop says nothing and records no mark on that stop.
func TestHookPopYieldsToTheRecallGate(t *testing.T) {
	r, do := popRig(t)
	do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: "write the parser"})
	tp := r.transcript(`{"type":"user","message":{"role":"user","content":"why did it fail?"}}`, editLine)
	r.kv("hook/gate/recall", "on")
	got := r.raw("Stop", fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp))
	if !strings.Contains(got, `"reason":"chatlog gate recall:`) || strings.Contains(got, "task/agentx") {
		t.Fatalf("the gate's reason alone: %s", got)
	}
	if n := r.popMarks(); n != 0 {
		t.Fatalf("the gate's block writes no mark: %d marks", n)
	}
}

// G5: the agent is named by the hook's environment (CHATLOG_AGENT), never guessed from the directory: a session with
// no name never pops, whatever its directory is called; a name the queue refuses passes silently.
func TestHookPopOnlyForANamedAgent(t *testing.T) {
	r, do := popRig(t)
	do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: "write the parser"})
	for _, c := range []struct {
		agent, cwd string
		block      bool
	}{
		{"", "/home/u/code/agentx", false},
		{"", "/work/fix/agentx", false},
		{"agent x", "/work/fix/agentx", false},
		{"agentx", "/home/u/code/kit", true},
	} {
		r.d.Agent = c.agent
		got := r.raw("Stop", fmt.Sprintf(`{"session_id":%q,"cwd":%q}`, "s-"+strings.ReplaceAll(c.agent+c.cwd, "/", "-"), c.cwd))
		if c.block != strings.Contains(got, "next 1/1 of task/agentx: write the parser") || !c.block && got != "" {
			t.Fatalf("agent %q cwd %q: want block %v, got %s", c.agent, c.cwd, c.block, got)
		}
	}
}

// With no session id no mark can be kept: a stop after a block passes, so the turn cannot loop.
func TestHookPopWithoutASessionNeverBlocksTwice(t *testing.T) {
	r, do := popRig(t)
	do(kvq.Request{Op: "push", Prefix: "task/agentx", Item: "one"})
	if got := r.raw("Stop", `{"cwd":"/w","stop_hook_active":true}`); got != "" {
		t.Fatalf("no session, after a block: passes: %s", got)
	}
}
