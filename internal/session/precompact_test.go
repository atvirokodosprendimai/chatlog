// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// madeUp is a setup's roles, made up: a resume command and a cursor prefix of its own.
var madeUp = system.Resolve(system.ResolveIn{Notes: []system.Note{
	{Key: "system/text/resume-command", Value: "/resume-made-up {name}"},
	{Key: "system/cursor", Value: "pos/"},
}}).Roles

// preCompact runs the PreCompact hook through Hook with env as the environment and the made-up roles, and returns what
// it did.
func preCompact(t *testing.T, f *Fake, env map[string]string, compact string, s config.Session, input string) (HookOut, error) {
	t.Helper()
	return Hook(HookIn{Event: "PreCompact", Input: []byte(input), Env: func(k string) string { return env[k] },
		Tmux: f, Dir: Dir(t.TempDir()), Compact: compact, Settings: s, Roles: madeUp})
}

func wantCalls(t *testing.T, f *Fake, want ...string) {
	t.Helper()
	if got := f.Calls(); !slices.Equal(got, want) {
		t.Fatalf("tmux calls:\n%s\nwant:\n%s", f, strings.Join(want, "\n"))
	}
}

const autoInput = `{"session_id":"0b6c6f0e-1d2a-4c3b-9e8f-7a6b5c4d3e2f","hook_event_name":"PreCompact","trigger":"auto"}`

// P1: clear, outside tmux: not blocked, no tmux call.
func TestPreCompactOutsideTmuxNotBlocked(t *testing.T) {
	f := NewFake(map[string]string{"%42": "work"})
	out, err := preCompact(t, f, map[string]string{}, config.CompactClear, config.Session{}, autoInput)
	if err != nil || out.Block {
		t.Fatalf("out %+v err %v: want no block, no error", out, err)
	}
	wantCalls(t, f)
}

// P2: clear, inside tmux: blocked, the reason is the text compact-blocked with what is typed.
func TestPreCompactInsideTmuxBlocked(t *testing.T) {
	f := NewFake(map[string]string{"%42": "work"})
	out, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, config.CompactClear, config.Session{}, autoInput)
	if err != nil || !out.Block {
		t.Fatalf("out %+v err %v: want a block, no error", out, err)
	}
	want := "compaction blocked by chatlog (hooks.compact clear): /clear and /resume-made-up work follow; write down where the work stands now"
	if out.Reason != want {
		t.Fatalf("reason %q, want %q", out.Reason, want)
	}
}

// P3: /clear after clear_delay, then the resume command clear_wake_delay later, into its own pane; defaults and
// session.json.
func TestPreCompactTypesClearThenResumeIntoOwnPane(t *testing.T) {
	f := NewFake(map[string]string{"%42": "work", "%7": "other"})
	if _, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, config.CompactClear, config.Session{}, autoInput); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f, "session-of %42", "type %42 2s /clear", "type %42 4s /resume-made-up work")

	f = NewFake(map[string]string{"%42": "work", "%7": "other"})
	s := config.Session{ClearDelay: "1s", ClearWakeDelay: "3s"}
	if _, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%7"}, config.CompactClear, s, autoInput); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, f, "session-of %7", "type %7 1s /clear", "type %7 3s /resume-made-up other")
}

// No resume command set (the default roles): only the clear command is typed, and the reason says so.
func TestPreCompactDefaultRolesTypeOnlyTheClear(t *testing.T) {
	f := NewFake(map[string]string{"%42": "work"})
	out, err := Hook(HookIn{Event: "PreCompact", Input: []byte(autoInput), Env: func(k string) string { return map[string]string{"TMUX_PANE": "%42"}[k] },
		Tmux: f, Dir: Dir(t.TempDir()), Compact: config.CompactClear})
	want := HookOut{Block: true, Reason: "compaction blocked by chatlog (hooks.compact clear): /clear follow; write down where the work stands now"}
	if err != nil || out != want {
		t.Fatalf("out %+v err %v, want %+v", out, err, want)
	}
	wantCalls(t, f, "session-of %42", "type %42 2s /clear")
}

// P4: hooks.compact unset: no block, nothing typed, no tmux call at all.
func TestPreCompactUnsetNothing(t *testing.T) {
	f := NewFake(map[string]string{"%42": "work"})
	out, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, "", config.Session{}, autoInput)
	if err != nil || out.Block {
		t.Fatalf("out %+v err %v: want no block, no error", out, err)
	}
	wantCalls(t, f)
}

// P5: a tmux name breaking the rule: the resume command with no name, the block holds.
func TestPreCompactBadNameResumeWithoutName(t *testing.T) {
	for _, panes := range []map[string]string{{"%42": "-bad"}, {"%42": "my work"}, {"%42": "my.proj"}} {
		f := NewFake(panes)
		out, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, config.CompactClear, config.Session{}, autoInput)
		if err != nil || !out.Block {
			t.Fatalf("panes %v: out %+v err %v: want a block, no error", panes, out, err)
		}
		if !strings.Contains(out.Reason, "/resume-made-up  follow") {
			t.Fatalf("panes %v: reason %q names a session", panes, out.Reason)
		}
		wantCalls(t, f, "session-of %42", "type %42 2s /clear", "type %42 4s /resume-made-up ")
	}
}

// A pane tmux does not answer for (a stale $TMUX_PANE): no block, nothing typed, the error for the log.
func TestPreCompactUnknownPaneNotBlocked(t *testing.T) {
	f := NewFake(map[string]string{})
	out, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, config.CompactClear, config.Session{}, autoInput)
	if err == nil || out.Block {
		t.Fatalf("out %+v err %v: want no block and the error", out, err)
	}
	wantCalls(t, f, "session-of %42")
}

// P6: a manual compaction is handled as an automatic one.
func TestPreCompactManualAndAutoAlike(t *testing.T) {
	var outs []HookOut
	var calls [][]string
	for _, trigger := range []string{"manual", "auto"} {
		f := NewFake(map[string]string{"%42": "work"})
		in := strings.Replace(autoInput, `"auto"`, `"`+trigger+`"`, 1)
		out, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, config.CompactClear, config.Session{}, in)
		if err != nil || !out.Block {
			t.Fatalf("%s: out %+v err %v: want a block, no error", trigger, out, err)
		}
		outs, calls = append(outs, out), append(calls, f.Calls())
	}
	if outs[0] != outs[1] || !slices.Equal(calls[0], calls[1]) || len(calls[0]) != 3 {
		t.Fatalf("manual %+v %q, auto %+v %q: want the same block and the same three calls", outs[0], calls[0], outs[1], calls[1])
	}
}

// When the typing cannot start nothing is blocked: a block with nothing typed would leave the session stuck.
func TestPreCompactTypeLaterFailsNotBlocked(t *testing.T) {
	f := NewFake(map[string]string{"%42": "work"})
	boom := errors.New("boom")
	f.FailType(boom)
	out, err := preCompact(t, f, map[string]string{"TMUX_PANE": "%42"}, config.CompactClear, config.Session{}, autoInput)
	if out.Block || !errors.Is(err, boom) {
		t.Fatalf("out %+v err %v: want no block and the typing error", out, err)
	}
	wantCalls(t, f, "session-of %42", "type %42 2s /clear", "type %42 4s /resume-made-up work")
}
