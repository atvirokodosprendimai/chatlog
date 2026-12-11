// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
)

// stopRun runs the Stop hook part in pane (empty: outside tmux) with a Fake where %7 is in session sess.
func stopRun(t *testing.T, dir, pane, sess string, s config.Session) (HookOut, *Fake, error) {
	t.Helper()
	f := NewFake(map[string]string{"%7": sess})
	env := map[string]string{"TMUX_PANE": pane}
	out, err := Hook(HookIn{Event: "Stop", Input: []byte(`{}`), Env: func(k string) string { return env[k] }, Tmux: f, Dir: dir, Settings: s})
	return out, f, err
}

func leaveMarker(t *testing.T, dir, name string) string {
	t.Helper()
	p := MarkerFile(dir, name)
	if err := writeWhole(p, nil); err != nil {
		t.Fatal(err)
	}
	return p
}

// T1, T6: no marker: nothing typed, tmux not even asked, the hook's answer untouched.
func TestStopNoMarkerNothingTyped(t *testing.T) {
	out, f, err := stopRun(t, t.TempDir(), "%7", "work", config.Session{})
	if err != nil || out != (HookOut{}) {
		t.Fatalf("got %+v, %v", out, err)
	}
	if got := f.String(); got != "" {
		t.Fatalf("tmux calls %q", got)
	}
}

// T2, T3, T6: the marker: /compact typed into its own pane after compact_delay (default 2s), the marker gone after.
func TestStopMarkerTypesCompact(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "work")
	out, f, err := stopRun(t, dir, "%7", "work", config.Session{})
	if err != nil || out != (HookOut{}) {
		t.Fatalf("got %+v, %v", out, err)
	}
	if got := f.String(); got != "session-of %7\ntype %7 2s /compact" {
		t.Fatalf("tmux calls %q", got)
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the marker is still there: %v", err)
	}
}

// T2: compact_delay from session.json is the pause.
func TestStopCompactDelayFromSettings(t *testing.T) {
	dir := t.TempDir()
	leaveMarker(t, dir, "work")
	_, f, err := stopRun(t, dir, "%7", "work", config.Session{CompactDelay: "5s"})
	if got := f.String(); err != nil || got != "session-of %7\ntype %7 5s /compact" {
		t.Fatalf("%v, tmux calls %q", err, got)
	}
}

// T4, T6: outside tmux nothing: tmux is not asked, the marker stays.
func TestStopOutsideTmuxNothing(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "work")
	out, f, err := stopRun(t, dir, "", "work", config.Session{})
	if err != nil || out != (HookOut{}) || len(f.Calls()) != 0 {
		t.Fatalf("got %+v, %v, tmux %v", out, err, f.Calls())
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the marker went: %v", err)
	}
}

// T5, T6: a tmux name breaking the rule: nothing typed, its marker left as it was.
func TestStopBadNameNothing(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "a b")
	out, f, err := stopRun(t, dir, "%7", "a b", config.Session{})
	if err != nil || out != (HookOut{}) {
		t.Fatalf("got %+v, %v", out, err)
	}
	if got := f.String(); got != "session-of %7" {
		t.Fatalf("tmux calls %q", got)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the marker went: %v", err)
	}
}

// A tmux that does not answer: its error for the log, nothing typed, the marker kept, never a block.
func TestStopTmuxFailsNothingTyped(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "work")
	f := NewFake(map[string]string{"%7": "work"})
	f.Fail(errors.New("no server"))
	env := map[string]string{"TMUX_PANE": "%7"}
	out, err := Hook(HookIn{Event: "Stop", Env: func(k string) string { return env[k] }, Tmux: f, Dir: dir})
	if err == nil || out != (HookOut{}) || f.String() != "session-of %7" {
		t.Fatalf("got %+v, %v, tmux %q", out, err, f.String())
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the marker went: %v", err)
	}
}

// The typist cannot start: the error for the log, and the marker is back for the next Stop.
func TestStopTypeFailsMarkerBack(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "work")
	f := NewFake(map[string]string{"%7": "work"})
	f.FailType(errors.New("no sh"))
	env := map[string]string{"TMUX_PANE": "%7"}
	out, err := Hook(HookIn{Event: "Stop", Env: func(k string) string { return env[k] }, Tmux: f, Dir: dir})
	if err == nil || out != (HookOut{}) {
		t.Fatalf("got %+v, %v: want the error, no block", out, err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the marker is not back: %v", err)
	}
}

// A marker older than cursor_fresh (its session ended before its Stop): removed, nothing typed.
func TestStopStaleMarkerDropped(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "work")
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	f := NewFake(map[string]string{"%7": "work"})
	env := map[string]string{"TMUX_PANE": "%7"}
	out, err := Hook(HookIn{Event: "Stop", Env: func(k string) string { return env[k] }, Tmux: f, Dir: dir,
		Now: old.Add(10*time.Minute + time.Second)})
	if err != nil || out != (HookOut{}) || f.String() != "session-of %7" {
		t.Fatalf("got %+v, %v, tmux %q", out, err, f.String())
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stale marker is still there: %v", err)
	}
}

// A non-interactive child (claude -p: CLAUDE_CODE_ENTRYPOINT sdk-cli) inherits the pane: none of its hooks act.
func TestHookSDKChildNothing(t *testing.T) {
	dir := t.TempDir()
	p := leaveMarker(t, dir, "work")
	f := NewFake(map[string]string{"%7": "work"})
	env := map[string]string{"TMUX_PANE": "%7"}
	for _, ev := range []string{"SessionStart", "PreCompact", "Stop"} {
		out, err := Hook(HookIn{Event: ev, Input: []byte(`{"session_id":"0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"}`),
			Env: func(k string) string { return env[k] }, Tmux: f, Dir: dir, Compact: config.CompactClear, Entrypoint: "sdk-cli"})
		if err != nil || out != (HookOut{}) {
			t.Fatalf("%s: got %+v, %v", ev, out, err)
		}
	}
	if f.String() != "" {
		t.Fatalf("tmux calls %q", f.String())
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("the marker went: %v", err)
	}
}
