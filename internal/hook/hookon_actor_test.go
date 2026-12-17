// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The note parameter actor (docs/hooks.md): main acts only on an event whose hook input has no agent_id, sub only on one
// that has. A note skipped by actor is as a note that did not match: no counter move, no say, no deny, no HookOn row.

// agent is the agent_id member of a hook input, "" for the main session's call.
func agent(id string) string {
	if id == "" {
		return ""
	}
	return fmt.Sprintf(`,"agent_id":%q`, id)
}

func TestHookActorMainDenyAtPreToolUse(t *testing.T) {
	pre := func(r *rig, id, aid string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":"ls x"}%s}`, id, agent(aid)))
	}
	notes := []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/tool", "Bash", "hook/on/pretool/d/action", "deny no way", "hook/on/pretool/d/actor", "main"}

	sub := newRig(t)
	sub.off("ingest")
	sub.kv(notes...)
	if got := pre(sub, "t1", "a1"); strings.Contains(got, "deny") || strings.Contains(got, "no way") {
		t.Fatalf("a subagent's call is not denied by an actor=main note: %s", got)
	}
	if rows := sub.hookOnRows(); len(rows) != 0 {
		t.Fatalf("a note skipped by actor logged: %v", rows)
	}

	main := newRig(t)
	main.off("ingest")
	main.kv(notes...)
	if got := pre(main, "t2", ""); !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, "no way") {
		t.Fatalf("the main session's call is denied: %s", got)
	}
	if want := []string{"pretool/d | deny key=" + sha16("ls x") + " count=0"}; !slices.Equal(main.hookOnRows(), want) {
		t.Fatalf("rows %v, want %v", main.hookOnRows(), want)
	}
}

func TestHookActorSubDenyAtPreToolUse(t *testing.T) {
	pre := func(r *rig, id, aid string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":"ls x"}%s}`, id, agent(aid)))
	}
	notes := []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/tool", "Bash", "hook/on/pretool/d/action", "deny no way", "hook/on/pretool/d/actor", "sub", "hook/on/pretool/d/lift", "never"}

	sub := newRig(t)
	sub.off("ingest")
	sub.kv(notes...)
	if got := pre(sub, "t1", "a1"); !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, "no way") {
		t.Fatalf("a subagent's call is denied by an actor=sub note: %s", got)
	}
	if want := []string{"pretool/d | deny key=" + sha16("ls x") + " count=0"}; !slices.Equal(sub.hookOnRows(), want) {
		t.Fatalf("rows %v, want %v", sub.hookOnRows(), want)
	}

	main := newRig(t)
	main.off("ingest")
	main.kv(notes...)
	if got := pre(main, "t2", ""); strings.Contains(got, "deny") || strings.Contains(got, "no way") {
		t.Fatalf("the main session's call is not denied by an actor=sub note: %s", got)
	}
	if rows := main.hookOnRows(); len(rows) != 0 {
		t.Fatalf("a note skipped by actor logged a HookOn row for d: %v", rows)
	}
}

func TestHookActorMainIncAtPostToolUse(t *testing.T) {
	post := func(r *rig, aid string) {
		r.raw("PostToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls x"},"tool_response":{"stdout":"a"}%s}`, agent(aid)))
	}
	notes := []string{"hook/on/posttool/n", "on", "hook/on/posttool/n/tool", "Bash", "hook/on/posttool/n/key", "none", "hook/on/posttool/n/action", "inc", "hook/on/posttool/n/actor", "main"}
	key := "counter/hook/n/s1/" + sha16("")

	sub := newRig(t)
	sub.off("ingest")
	sub.kv(notes...)
	post(sub, "a1")
	if n := sub.counter(key); n != 0 || len(sub.hookOnRows()) != 0 {
		t.Fatalf("a subagent's call moved an actor=main counter: %d %v", n, sub.hookOnRows())
	}

	main := newRig(t)
	main.off("ingest")
	main.kv(notes...)
	post(main, "")
	if n := main.counter(key); n != 1 {
		t.Fatalf("the main session's call moves the counter: %d, want 1", n)
	}
	if want := []string{"posttool/n | inc key=" + sha16("") + " count=1"}; !slices.Equal(main.hookOnRows(), want) {
		t.Fatalf("rows %v, want %v", main.hookOnRows(), want)
	}
}

func TestHookActorMainIncAtPermissionDenied(t *testing.T) {
	denied := func(r *rig, aid string) {
		r.raw("PermissionDenied", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"rm -rf /tmp/x"},"reason":"[Irreversible Local Destruction] removes a tree"%s}`, agent(aid)))
	}
	notes := []string{"hook/on/denied/n", "on", "hook/on/denied/n/tool", "Bash", "hook/on/denied/n/key", "none", "hook/on/denied/n/action", "inc", "hook/on/denied/n/actor", "main"}
	key := "counter/hook/n/s1/" + sha16("")

	sub := newRig(t)
	sub.off("ingest")
	sub.kv(notes...)
	denied(sub, "a1")
	if n := sub.counter(key); n != 0 || len(sub.hookOnRows()) != 0 {
		t.Fatalf("a subagent's denied call moved an actor=main counter: %d %v", n, sub.hookOnRows())
	}

	main := newRig(t)
	main.off("ingest")
	main.kv(notes...)
	denied(main, "")
	if n := main.counter(key); n != 1 {
		t.Fatalf("the main session's denied call moves the counter: %d, want 1", n)
	}
	if want := []string{"denied/n | inc key=" + sha16("") + " count=1"}; !slices.Equal(main.hookOnRows(), want) {
		t.Fatalf("rows %v, want %v", main.hookOnRows(), want)
	}
}

// A prompt has no agent_id: it is the main session's, so a sub note never says there and a main note does.
func TestHookActorSayAtUserPromptSubmit(t *testing.T) {
	const said = "actor-note-said"
	for _, c := range []struct {
		actor string
		want  bool
	}{{"sub", false}, {"main", true}} {
		r := newRig(t)
		r.off("ingest")
		r.kv("hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say "+said, "hook/on/prompt/hi/actor", c.actor)
		got, err := r.prompt("s1", "go on", "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, said) != c.want {
			t.Fatalf("actor=%s: said=%v, want %v: %q", c.actor, strings.Contains(got, said), c.want, got)
		}
		rows := r.hookOnRows()
		if c.want && len(rows) != 1 || !c.want && len(rows) != 0 {
			t.Fatalf("actor=%s: rows %v", c.actor, rows)
		}
	}
}
