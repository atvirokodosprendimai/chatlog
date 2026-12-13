// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// ftStore is the store of the first-use help with one step made to fail; it counts the calls it gets.
type ftStore struct {
	firstStore
	fail  string // "read", "sum" or "write"
	calls []string
}

var errFake = errors.New("a made-up store failure")

func (f *ftStore) KVReadFull(ctx context.Context, project string, keys, prefixes []string, at time.Time, withDeleted, full bool) ([]store.KV, error) {
	if f.calls = append(f.calls, "read"); f.fail == "read" {
		return nil, errFake
	}
	return f.firstStore.KVReadFull(ctx, project, keys, prefixes, at, withDeleted, full)
}

func (f *ftStore) KVSum(ctx context.Context, in store.KVSumIn) (store.KVSumOut, error) {
	if f.calls = append(f.calls, "sum"); f.fail == "sum" {
		return store.KVSumOut{}, errFake
	}
	return f.firstStore.KVSum(ctx, in)
}

func (f *ftStore) KVWriteOut(ctx context.Context, p store.KVPlan) (store.KVWriteResult, error) {
	if f.calls = append(f.calls, "write"); f.fail == "write" {
		return store.KVWriteResult{}, errFake
	}
	return f.firstStore.KVWriteOut(ctx, p)
}

// ftRig is a rig with the made-up registry under tools/ on.
func ftRig(t *testing.T) *rig {
	r := newRig(t)
	r.d.FirstTools = "tools/"
	if _, err := r.d.Store.KVWritePlan(context.Background(), store.KVPlan{Project: "unknown",
		Set: map[string]string{"tools/mytool": "mytool"}, Body: map[string]string{"tools/mytool": "mytool instructions\nmytool --help"}}); err != nil {
		t.Fatal(err)
	}
	return r
}

// answer sends one event as the hook client does and returns what it prints and the runs it makes.
func (r *rig) answer(event, js string) (Answer, error) {
	r.t.Helper()
	return RunAnswer(context.Background(), event, strings.NewReader(js), r.d)
}

func ftCall(session, agent, cmd string) string {
	b, _ := json.Marshal(map[string]any{"session_id": session, "agent_id": agent, "tool_name": "Bash", "tool_use_id": "u1",
		"tool_input": map[string]string{"command": cmd}})
	return string(b)
}

func ftInput(cmd string) Input {
	in, _ := json.Marshal(map[string]string{"command": cmd})
	return Input{Event: "PreToolUse", SessionID: "s1", ToolName: "Bash", ToolUseID: "u1", ToolInput: in}
}

func ftKeyOf(session, agent string) string { return hookon.FirstToolsKey(session, agent, "mytool") }

// ftRuns is the answer of a first use of mytool: its two help lines, the program argv0.
func ftRuns(argv0 string) []hookon.Run {
	return []hookon.Run{{Tool: "mytool", Argv: [][]string{{argv0, "instructions"}, {argv0, "--help"}}}}
}

// The server answers the runs, prints no help text of its own, and counts: once a session and agent.
func TestFirstToolsAnswersRunsOnceASessionAndAgent(t *testing.T) {
	r := ftRig(t)
	a, err := r.answer("PreToolUse", ftCall("s1", "", "mytool run x"))
	if err != nil || !reflect.DeepEqual(a.Runs, ftRuns("mytool")) || len(a.Out) != 0 {
		t.Fatalf("first call: runs %v, out %q, %v; want the two help lines and nothing printed", a.Runs, a.Out, err)
	}
	if n := r.counter(ftKeyOf("s1", "")); n != 1 {
		t.Fatalf("first call: count %d, want 1", n)
	}
	if rows := r.hookOnRows(); !slices.Equal(rows, []string{"first/mytool | run key=" + sha16("mytool")}) {
		t.Fatalf("rows %v", rows)
	}
	if a, _ := r.answer("PreToolUse", ftCall("s1", "", "mytool run y")); len(a.Runs) != 0 || len(a.Out) != 0 || r.counter(ftKeyOf("s1", "")) != 1 {
		t.Fatalf("second call: runs %v, out %q, count %d", a.Runs, a.Out, r.counter(ftKeyOf("s1", "")))
	}
	for _, c := range []struct{ session, agent string }{{"s2", ""}, {"s1", "a1"}} {
		if a, _ := r.answer("PreToolUse", ftCall(c.session, c.agent, "mytool run y")); !reflect.DeepEqual(a.Runs, ftRuns("mytool")) {
			t.Fatalf("session %q, agent %q: runs %v", c.session, c.agent, a.Runs)
		}
	}
}

func TestFirstToolsAHelpCallCountsWithoutRunning(t *testing.T) {
	r := ftRig(t)
	if a, _ := r.answer("PreToolUse", ftCall("s1", "", "mytool --help 2>&1")); len(a.Runs) != 0 || len(a.Out) != 0 || r.counter(ftKeyOf("s1", "")) != 1 {
		t.Fatalf("help call: runs %v, out %q, count %d", a.Runs, a.Out, r.counter(ftKeyOf("s1", "")))
	}
	if rows := r.hookOnRows(); !slices.Equal(rows, []string{"first/mytool | count key=" + sha16("mytool")}) {
		t.Fatalf("rows %v", rows)
	}
	if a, _ := r.answer("PreToolUse", ftCall("s1", "", "mytool run")); len(a.Runs) != 0 {
		t.Fatalf("after the help call: runs %v", a.Runs)
	}
}

// A call a note denies never reaches the piece: no registry read, no sum read, no run answered, nothing counted.
func TestFirstToolsACallANoteDeniesReadsNothing(t *testing.T) {
	r := ftRig(t)
	st := &ftStore{firstStore: r.d.Store}
	r.d.firstStore = st
	r.kv("hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/in", `\bmytool\b`,
		"hook/on/pretool/no/action", "deny not now", "hook/on/pretool/no/lift", "never")
	a, _ := r.answer("PreToolUse", ftCall("s1", "", "mytool run"))
	if !strings.Contains(string(a.Out), `"permissionDecision":"deny"`) || len(a.Runs) != 0 || len(st.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
		t.Fatalf("denied: %q, runs %v, store calls %v, count %d", a.Out, a.Runs, st.calls, r.counter(ftKeyOf("s1", "")))
	}
}

// A call a gate refuses never reaches the piece either.
func TestFirstToolsACallAGateRefusesReadsNothing(t *testing.T) {
	r := ftRig(t)
	st := &ftStore{firstStore: r.d.Store}
	r.d.firstStore = st
	r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/act/bash", `\bmytool\b`)
	in, _ := json.Marshal(map[string]any{"session_id": "s1", "tool_name": "Bash", "tool_use_id": "u1",
		"tool_input": map[string]string{"command": "mytool run"}, "transcript_path": r.transcript(userLine)})
	a, _ := r.answer("PreToolUse", string(in))
	if !strings.Contains(string(a.Out), `"permissionDecision":"deny"`) || len(a.Runs) != 0 || len(st.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
		t.Fatalf("refused by a gate: %q, runs %v, store calls %v, count %d", a.Out, a.Runs, st.calls, r.counter(ftKeyOf("s1", "")))
	}
}

// A ~/ use is answered as written: the client makes it its own HOME, so the server needs no home directory of its own
// and the use runs and counts.
func TestFirstToolsATildeUseIsAnsweredAsWritten(t *testing.T) {
	r := ftRig(t)
	runs, err := r.d.firstToolsWith(context.Background(), r.d.Store, ftInput("~/bin/mytool run"), false)
	if err != nil || !reflect.DeepEqual(runs, ftRuns("~/bin/mytool")) || r.counter(ftKeyOf("s1", "")) != 1 {
		t.Fatalf("a ~/ use: runs %v, %v, count %d", runs, err, r.counter(ftKeyOf("s1", "")))
	}
}

// Planning a first use never changes what is printed: with a note's context present, Out is the same bytes as with the
// role off, and the runs go back beside it for the client to make.
func TestFirstToolsPlanningLeavesOutUnchanged(t *testing.T) {
	note := []string{"hook/on/pretool/tell", "on", "hook/on/pretool/tell/tool", "Bash", "hook/on/pretool/tell/action", "say careful now"}
	on, off := ftRig(t), ftRig(t)
	off.d.FirstTools = ""
	on.kv(note...)
	off.kv(note...)
	a, aerr := on.answer("PreToolUse", ftCall("s1", "", "mytool run x"))
	b, berr := off.answer("PreToolUse", ftCall("s1", "", "mytool run x"))
	if aerr != nil || berr != nil || !reflect.DeepEqual(a.Runs, ftRuns("mytool")) || len(b.Runs) != 0 {
		t.Fatalf("on: runs %v, %v; off: runs %v, %v", a.Runs, aerr, b.Runs, berr)
	}
	if !strings.Contains(string(a.Out), "careful now") || string(a.Out) != string(b.Out) {
		t.Fatalf("on printed %q\noff printed %q\nwant the same bytes, the note's context in them", a.Out, b.Out)
	}
}

func TestFirstToolsNoUseRunsNothing(t *testing.T) {
	for _, cmd := range []string{"echo 'mytool run'", "cat ./mytool", "grep mytool f"} {
		r := ftRig(t)
		if a, _ := r.answer("PreToolUse", ftCall("s1", "", cmd)); len(a.Runs) != 0 || len(a.Out) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
			t.Fatalf("%q: runs %v, out %q", cmd, a.Runs, a.Out)
		}
	}
}

// A failed registry read, sum read or counter write answers no run and is returned for the log.
func TestFirstToolsAFailedStoreStepRunsNothing(t *testing.T) {
	for _, step := range []string{"read", "sum", "write"} {
		r := ftRig(t)
		st := &ftStore{firstStore: r.d.Store, fail: step}
		runs, err := r.d.firstToolsWith(context.Background(), st, ftInput("mytool run"), false)
		if runs != nil || !errors.Is(err, errFake) {
			t.Fatalf("%s fails: runs %v, %v", step, runs, err)
		}
	}
}

// With the role off the answer is the one of before, byte for byte, no run, and the registry is not read.
func TestFirstToolsRoleOffReadsNothing(t *testing.T) {
	r := ftRig(t)
	r.d.FirstTools = ""
	if a, err := r.answer("PreToolUse", ftCall("s1", "", "mytool run")); len(a.Out) != 0 || len(a.Runs) != 0 || r.counter(ftKeyOf("s1", "")) != 0 || len(r.hookOnRows()) != 0 {
		t.Fatalf("role off: %q, runs %v, %v, rows %v", a.Out, a.Runs, err, r.hookOnRows())
	}
	st := &ftStore{firstStore: r.d.Store}
	if runs, err := r.d.firstToolsWith(context.Background(), st, ftInput("mytool run"), false); runs != nil || err != nil || len(st.calls) != 0 {
		t.Fatalf("role off: runs %v, %v, store calls %v", runs, err, st.calls)
	}
}
