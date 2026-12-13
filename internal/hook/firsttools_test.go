// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// fakeRun is the first-use port of a test: it runs nothing and answers each argv with a made-up help text; it keeps
// each run's argv and deadline, and calls after (if set) after each run.
type fakeRun struct {
	calls     [][]string
	deadlines []time.Time
	after     func()
}

func (f *fakeRun) run(_ context.Context, in RunIn) RunOut {
	f.calls, f.deadlines = append(f.calls, in.Argv), append(f.deadlines, in.Deadline)
	if f.after != nil {
		f.after()
	}
	return RunOut{Output: "usage: " + strings.Join(in.Argv, " ") + " [flags]\n"}
}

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

// ftRig is a rig with the made-up registry under tools/ on and a fake port.
func ftRig(t *testing.T) (*rig, *fakeRun) {
	r := newRig(t)
	f := &fakeRun{}
	r.d.FirstTools, r.d.Run = "tools/", f.run
	if _, err := r.d.Store.KVWritePlan(context.Background(), store.KVPlan{Project: "unknown",
		Set: map[string]string{"tools/mytool": "mytool"}, Body: map[string]string{"tools/mytool": "mytool instructions\nmytool --help"}}); err != nil {
		t.Fatal(err)
	}
	return r, f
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

const ftHelp = "first use of mytool in this session: mytool instructions\nusage: mytool instructions [flags]\n" +
	"first use of mytool in this session: mytool --help\nusage: mytool --help [flags]"

func TestFirstToolsRunsOnceASessionAndAgent(t *testing.T) {
	r, f := ftRig(t)
	got, err := r.run("PreToolUse", ftCall("s1", "", "mytool run x"))
	if err != nil || got != ftHelp {
		t.Fatalf("first call: %q %v, want the help", got, err)
	}
	if !slices.EqualFunc(f.calls, [][]string{{"mytool", "instructions"}, {"mytool", "--help"}}, slices.Equal) {
		t.Fatalf("runs %v", f.calls)
	}
	if want := r.now.Add(4 * time.Second); !slices.Equal(f.deadlines, []time.Time{want, want}) {
		t.Fatalf("one shared deadline 4 s after the hook's clock: %v, want %v", f.deadlines, want)
	}
	if rows := r.hookOnRows(); !slices.Equal(rows, []string{"first/mytool | run key=" + sha16("mytool")}) {
		t.Fatalf("rows %v", rows)
	}
	if got, _ := r.run("PreToolUse", ftCall("s1", "", "mytool run y")); got != "" || len(f.calls) != 2 || r.counter(ftKeyOf("s1", "")) != 1 {
		t.Fatalf("second call: %q, runs %v, count %d", got, f.calls, r.counter(ftKeyOf("s1", "")))
	}
	if got, _ := r.run("PreToolUse", ftCall("s2", "", "mytool run y")); got != ftHelp {
		t.Fatalf("another session: %q", got)
	}
	if got, _ := r.run("PreToolUse", ftCall("s1", "a1", "mytool run y")); got != ftHelp {
		t.Fatalf("a subagent: %q", got)
	}
}

// A line whose turn comes after the shared deadline is not run, never started.
func TestFirstToolsALinePastTheDeadlineIsNotRun(t *testing.T) {
	r, f := ftRig(t)
	f.after = func() { r.now = r.now.Add(11 * time.Second) }
	got, _ := r.run("PreToolUse", ftCall("s1", "", "mytool run x"))
	want := "first use of mytool in this session: mytool instructions\nusage: mytool instructions [flags]\n" +
		"first use of mytool in this session: mytool --help: not run (deadline)"
	if got != want || len(f.calls) != 1 {
		t.Fatalf("got %q, runs %v", got, f.calls)
	}
}

func TestFirstToolsAHelpCallCountsWithoutRunning(t *testing.T) {
	r, f := ftRig(t)
	if got, _ := r.run("PreToolUse", ftCall("s1", "", "mytool --help 2>&1")); got != "" || len(f.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 1 {
		t.Fatalf("help call: %q, runs %v, count %d", got, f.calls, r.counter(ftKeyOf("s1", "")))
	}
	if rows := r.hookOnRows(); !slices.Equal(rows, []string{"first/mytool | count key=" + sha16("mytool")}) {
		t.Fatalf("rows %v", rows)
	}
	if got, _ := r.run("PreToolUse", ftCall("s1", "", "mytool run")); got != "" || len(f.calls) != 0 {
		t.Fatalf("after the help call: %q, runs %v", got, f.calls)
	}
}

// A call a note denies never reaches the piece: no registry read, no sum read, nothing run or counted.
func TestFirstToolsACallANoteDeniesReadsNothing(t *testing.T) {
	r, f := ftRig(t)
	st := &ftStore{firstStore: r.d.Store}
	r.d.firstStore = st
	r.kv("hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/in", `\bmytool\b`,
		"hook/on/pretool/no/action", "deny not now", "hook/on/pretool/no/lift", "never")
	out := r.raw("PreToolUse", ftCall("s1", "", "mytool run"))
	if !strings.Contains(out, `"permissionDecision":"deny"`) || strings.Contains(out, "first use") || len(st.calls) != 0 || len(f.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
		t.Fatalf("denied: %q, store calls %v, runs %v, count %d", out, st.calls, f.calls, r.counter(ftKeyOf("s1", "")))
	}
}

// A call a gate refuses never reaches the piece either.
func TestFirstToolsACallAGateRefusesReadsNothing(t *testing.T) {
	r, f := ftRig(t)
	st := &ftStore{firstStore: r.d.Store}
	r.d.firstStore = st
	r.kv("hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/act/bash", `\bmytool\b`)
	in, _ := json.Marshal(map[string]any{"session_id": "s1", "tool_name": "Bash", "tool_use_id": "u1",
		"tool_input": map[string]string{"command": "mytool run"}, "transcript_path": r.transcript(userLine)})
	out := r.raw("PreToolUse", string(in))
	if !strings.Contains(out, `"permissionDecision":"deny"`) || strings.Contains(out, "first use") || len(st.calls) != 0 || len(f.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
		t.Fatalf("refused by a gate: %q, store calls %v, runs %v, count %d", out, st.calls, f.calls, r.counter(ftKeyOf("s1", "")))
	}
}

// No home directory to be found (logged): a ~/ path is not run, said so, and not counted.
func TestFirstToolsNoHomeIsNotRunNorCounted(t *testing.T) {
	r, f := ftRig(t)
	t.Setenv("HOME", "")
	got, err := r.d.firstToolsWith(context.Background(), r.d.Store, ftInput("~/bin/mytool run"), false)
	if got != "first use of mytool in this session: ~/bin/mytool instructions: not run (no home directory)\n"+
		"first use of mytool in this session: ~/bin/mytool --help: not run (no home directory)" ||
		err == nil || !strings.Contains(err.Error(), "home") || len(f.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
		t.Fatalf("no home: %q %v, runs %v, count %d", got, err, f.calls, r.counter(ftKeyOf("s1", "")))
	}
}

func TestFirstToolsNoUseRunsNothing(t *testing.T) {
	for _, cmd := range []string{"echo 'mytool run'", "cat ./mytool", "grep mytool f"} {
		r, f := ftRig(t)
		if got, _ := r.run("PreToolUse", ftCall("s1", "", cmd)); got != "" || len(f.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 {
			t.Fatalf("%q: %q, runs %v", cmd, got, f.calls)
		}
	}
}

// A failed registry read, sum read or counter write runs nothing and is returned for the log.
func TestFirstToolsAFailedStoreStepRunsNothing(t *testing.T) {
	for _, step := range []string{"read", "sum", "write"} {
		r, f := ftRig(t)
		st := &ftStore{firstStore: r.d.Store, fail: step}
		got, err := r.d.firstToolsWith(context.Background(), st, ftInput("mytool run"), false)
		if got != "" || !errors.Is(err, errFake) || len(f.calls) != 0 {
			t.Fatalf("%s fails: %q %v, runs %v", step, got, err, f.calls)
		}
	}
}

// With the role off the answer is the one of before, byte for byte, and the registry is not read.
func TestFirstToolsRoleOffReadsNothing(t *testing.T) {
	r, f := ftRig(t)
	r.d.FirstTools = ""
	if out := r.raw("PreToolUse", ftCall("s1", "", "mytool run")); out != "" || len(f.calls) != 0 || r.counter(ftKeyOf("s1", "")) != 0 || len(r.hookOnRows()) != 0 {
		t.Fatalf("role off: %q, runs %v, rows %v", out, f.calls, r.hookOnRows())
	}
	st := &ftStore{firstStore: r.d.Store}
	if got, err := r.d.firstToolsWith(context.Background(), st, ftInput("mytool run"), false); got != "" || err != nil || len(st.calls) != 0 {
		t.Fatalf("role off: %q %v, store calls %v", got, err, st.calls)
	}
}
