// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	recID  = "0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	recID2 = "1c2d3e4f-5a6b-4c7d-8e9f-0a1b2c3d4e5f"
)

// startHook runs the SessionStart hook with env and the event {"session_id": id}, state in dir.
func startHook(t *testing.T, f *Fake, env map[string]string, dir, id string) {
	t.Helper()
	out, err := Hook(HookIn{
		Event: "SessionStart",
		Input: []byte(`{"session_id":"` + id + `"}`),
		Env:   func(k string) string { return env[k] },
		Tmux:  f,
		Dir:   dir,
	})
	if err != nil {
		t.Fatalf("Hook: %v", err)
	}
	if out != (HookOut{}) {
		t.Fatalf("Hook out = %+v, want no block", out)
	}
}

// entries is the names in dir; a dir that does not exist has none.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range des {
		out = append(out, de.Name())
	}
	return out
}

func readRecord(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(IDFile(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var inTmux = map[string]string{"TMUX_PANE": "%7", "TMUX": "/tmp/tmux-1/default,1,0"}

// R1: the id is recorded under the tmux session's name.
func TestRecordIDUnderName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")
	f := NewFake(map[string]string{"%7": "work"})
	startHook(t, f, inTmux, dir, recID)
	if got := readRecord(t, dir, "work"); got != recID+"\n" {
		t.Fatalf("record = %q, want %q", got, recID+"\n")
	}
	if got := entries(t, dir); len(got) != 1 {
		t.Fatalf("state dir = %v, want only work (no temp file left)", got)
	}
	if c := f.Calls(); len(c) != 1 || c[0] != "session-of %7" {
		t.Fatalf("tmux calls = %q, want [session-of %%7]", c)
	}
}

// R2: an id of the wrong shape is refused: nothing recorded.
func TestRecordBadIDRefused(t *testing.T) {
	for _, id := range []string{"../../x", "", strings.ToUpper(recID), recID + "0"} {
		dir := filepath.Join(t.TempDir(), "session")
		startHook(t, NewFake(map[string]string{"%7": "work"}), inTmux, dir, id)
		if got := entries(t, dir); len(got) != 0 {
			t.Errorf("id %q: state dir = %v, want nothing", id, got)
		}
	}
}

// R3: a tmux session name breaking the rule is refused: nothing recorded.
func TestRecordBadNameRefused(t *testing.T) {
	for _, name := range []string{"../x", "-x", "a b", ""} {
		root := t.TempDir()
		dir := filepath.Join(root, "session")
		startHook(t, NewFake(map[string]string{"%7": name}), inTmux, dir, recID)
		if got := entries(t, dir); len(got) != 0 {
			t.Errorf("name %q: state dir = %v, want nothing", name, got)
		}
		if got := entries(t, root); len(got) != 0 {
			t.Errorf("name %q: beside the state dir = %v, want nothing", name, got)
		}
	}
}

// R4: outside tmux (no TMUX_PANE) no tmux call is made, nothing is recorded, the hook does not block.
func TestRecordOutsideTmux(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")
	f := NewFake(map[string]string{"%7": "work"})
	startHook(t, f, map[string]string{}, dir, recID)
	if c := f.Calls(); len(c) != 0 {
		t.Fatalf("tmux calls = %q, want none", c)
	}
	if got := entries(t, dir); len(got) != 0 {
		t.Fatalf("state dir = %v, want nothing", got)
	}
}

// R5: a later /clear in the same tmux session gives a new id that replaces the record.
func TestRecordClearReplaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")
	f := NewFake(map[string]string{"%7": "work"})
	startHook(t, f, inTmux, dir, recID)
	startHook(t, f, inTmux, dir, recID2)
	if got := readRecord(t, dir, "work"); got != recID2+"\n" {
		t.Fatalf("record = %q, want %q", got, recID2+"\n")
	}
	if got := entries(t, dir); len(got) != 1 {
		t.Fatalf("state dir = %v, want only work", got)
	}
}

// A tmux answer that fails is returned for the hook's log; nothing is recorded and the hook does not block.
func TestRecordTmuxFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session")
	f := NewFake(map[string]string{"%7": "work"})
	f.Fail(errors.New("no server"))
	out, err := Hook(HookIn{
		Event: "SessionStart",
		Input: []byte(`{"session_id":"` + recID + `"}`),
		Env:   func(k string) string { return inTmux[k] },
		Tmux:  f,
		Dir:   dir,
	})
	if err == nil || out != (HookOut{}) {
		t.Fatalf("Hook = %+v, %v; want no block and the tmux error", out, err)
	}
	if got := entries(t, dir); len(got) != 0 {
		t.Fatalf("state dir = %v, want nothing", got)
	}
}
