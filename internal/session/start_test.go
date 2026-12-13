// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
)

const testID = "0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"

// planOK is Plan(in) that must not fail.
func planOK(t *testing.T, in PlanIn) PlanOut {
	t.Helper()
	out, err := Plan(in)
	if err != nil {
		t.Fatalf("Plan(%+v): %v", in, err)
	}
	return out
}

// stateWith is a state dir where NAME work holds content (nil: no record), and its reader.
func stateWith(t *testing.T, name string, content []byte) PlanIn {
	t.Helper()
	dir := t.TempDir()
	if content != nil {
		if err := os.WriteFile(IDFile(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return PlanIn{Name: name, Cwd: "/w", Dir: dir, ReadFile: os.ReadFile}
}

func argvIs(t *testing.T, out PlanOut, want ...string) {
	t.Helper()
	if !slices.Equal(out.New.Argv, want) {
		t.Fatalf("argv = %q, want %q", out.New.Argv, want)
	}
}

// S1
func TestPlanDefaultNameIsFolder(t *testing.T) {
	out := planOK(t, PlanIn{Cwd: "/home/u/code/my proj"})
	if out.Name != "my-proj" || out.New.Name != "my-proj" || out.New.Dir != "/home/u/code/my proj" {
		t.Fatalf("got name %q, new %+v", out.Name, out.New)
	}
	argvIs(t, out, "claude", "-n", "my-proj")
}

// S2
func TestPlanDefaultNameRootIsClaude(t *testing.T) {
	if out := planOK(t, PlanIn{Cwd: "/"}); out.Name != "claude" {
		t.Fatalf("name = %q, want claude", out.Name)
	}
}

// S3
func TestPlanDefaultNameDropsLeadingDot(t *testing.T) {
	if out := planOK(t, PlanIn{Cwd: "/x/.dots"}); out.Name != "dots" {
		t.Fatalf("name = %q, want dots", out.Name)
	}
}

// a '.' in the folder's name is made '-' (the NAME rule has no '.')
func TestPlanDefaultNameMapsDot(t *testing.T) {
	if out := planOK(t, PlanIn{Cwd: "/x/a.b"}); out.Name != "a-b" {
		t.Fatalf("name = %q, want a-b", out.Name)
	}
}

// S4, S5, and a NAME with '.' (tmux rewrites '.' to '_', so has-session =NAME would miss it)
func TestPlanBadNameRefused(t *testing.T) {
	for _, n := range []string{"a b", "-x", "a.b"} {
		_, err := Plan(PlanIn{Name: n, Cwd: "/w"})
		if !errors.Is(err, ErrBadName) || !strings.Contains(err.Error(), NameRule) {
			t.Errorf("Plan(%q) = %v, want ErrBadName with the rule", n, err)
		}
	}
}

// S6, S11
func TestPlanRestoreNoRecordStartsNew(t *testing.T) {
	in := stateWith(t, "work", nil)
	in.Restore = true
	out := planOK(t, in)
	argvIs(t, out, "claude", "-n", "work")
	if !slices.Contains(out.Notes, "no recorded session for work, starting a new one") {
		t.Fatalf("notes = %q, want the no-record note", out.Notes)
	}
}

// S7
func TestPlanStartIgnoresRecord(t *testing.T) {
	out := planOK(t, stateWith(t, "work", []byte(testID+"\n")))
	argvIs(t, out, "claude", "-n", "work")
	for _, n := range out.Notes {
		if strings.Contains(n, "no recorded") {
			t.Fatalf("start (not restore) said %q", n)
		}
	}
}

// S8
func TestPlanRestoreResumesRecordedID(t *testing.T) {
	in := stateWith(t, "work", []byte(testID+"\n"))
	in.Restore = true
	argvIs(t, planOK(t, in), "claude", "--resume", testID, "-n", "work")
}

// S9
func TestPlanRestoreRecordNotAnIDStartsNew(t *testing.T) {
	in := stateWith(t, "work", []byte("not-an-id\n"))
	in.Restore = true
	argvIs(t, planOK(t, in), "claude", "-n", "work")
}

// S10
func TestPlanRestoreRecordWithoutNewline(t *testing.T) {
	in := stateWith(t, "nonl", []byte(testID))
	in.Restore = true
	argvIs(t, planOK(t, in), "claude", "--resume", testID, "-n", "nonl")
}

// startOK plans in and starts it on f, returning what it printed.
func startOK(t *testing.T, f *Fake, in PlanIn) string {
	t.Helper()
	var buf bytes.Buffer
	if _, err := Start(StartIn{Plan: planOK(t, in), Tmux: f, Out: &buf}); err != nil {
		t.Fatalf("Start: %v\n%s", err, f)
	}
	return buf.String()
}

func callsAre(t *testing.T, f *Fake, want ...string) {
	t.Helper()
	if got := f.Calls(); !slices.Equal(got, want) {
		t.Fatalf("calls:\n%s\nwant:\n%s", f, strings.Join(want, "\n"))
	}
}

// S11 at Start: the no-record note reaches the user.
func TestStartRestoreNoRecordSaysSo(t *testing.T) {
	in := stateWith(t, "work", nil)
	in.Restore = true
	if out := startOK(t, NewFake(nil), in); !strings.Contains(out, "chatlog session: no recorded session for work, starting a new one\n") {
		t.Fatalf("printed %q", out)
	}
}

// S12
func TestStartKillsRunningSessionFirst(t *testing.T) {
	f := NewFake(map[string]string{"%1": "work"})
	out := startOK(t, f, PlanIn{Name: "work", Cwd: "/w"})
	callsAre(t, f, "has work", "kill work", "new work dir=/w exec claude -n work", "attach work")
	if !strings.Contains(out, "stopped tmux session work") {
		t.Fatalf("printed %q", out)
	}
}

func TestStartNoRunningSessionNoKill(t *testing.T) {
	f := NewFake(nil)
	startOK(t, f, PlanIn{Name: "work", Cwd: "/w"})
	callsAre(t, f, "has work", "new work dir=/w exec claude -n work", "attach work")
}

// S13: --wake types the resume command; with none set (the default) nothing is typed and a note says why.
func TestStartWakeQueuesResume(t *testing.T) {
	f := NewFake(nil)
	startOK(t, f, PlanIn{Name: "work", Cwd: "/w", Wake: true, Settings: config.Session{WakeDelay: "7s"}, Roles: madeUp})
	callsAre(t, f, "has work", "new work dir=/w exec claude -n work", "type =work: 7s /resume-made-up work", "attach work")
	if p := planOK(t, PlanIn{Name: "work", Cwd: "/w", Wake: true, Roles: madeUp}); p.Wake.Lines[0].After != config.DefaultWakeDelay {
		t.Fatalf("default wake = %s", p.Wake.Lines[0].After)
	}
	f = NewFake(nil)
	if out := startOK(t, f, PlanIn{Name: "work", Cwd: "/w", Wake: true}); !strings.Contains(out, "chatlog session: --wake types nothing: no resume command is set (system/text/resume-command)\n") {
		t.Fatalf("printed %q", out)
	}
	callsAre(t, f, "has work", "new work dir=/w exec claude -n work", "attach work")
}

// S14
func TestStartInsideTmuxSwitches(t *testing.T) {
	f := NewFake(nil)
	startOK(t, f, PlanIn{Name: "work", Cwd: "/w", Inside: true})
	callsAre(t, f, "has work", "new work dir=/w exec claude -n work", "switch work")
}

// S15
func TestPlanExtraArgsAfterSessionArgs(t *testing.T) {
	in := stateWith(t, "work", []byte(testID))
	in.Restore, in.Extra, in.Settings = true, []string{"--model", "x y"}, config.Session{Args: []string{"--a"}}
	argvIs(t, planOK(t, in), "claude", "--a", "--resume", testID, "-n", "work", "--model", "x y")
}

// S17
func TestStartCommandArgsEnvFromSettings(t *testing.T) {
	f := NewFake(nil)
	set := config.Session{Command: "cl2", Args: []string{"--x"}, Env: map[string]string{"K": "v"}}
	startOK(t, f, PlanIn{Name: "work", Cwd: "/w", Settings: set})
	callsAre(t, f, "has work", "new work dir=/w exec env K=v cl2 --x -n work", "attach work")
}

func TestStartStopsAtFirstError(t *testing.T) {
	f := NewFake(nil)
	f.Fail(errors.New("boom"))
	if _, err := Start(StartIn{Plan: planOK(t, PlanIn{Name: "work", Cwd: "/w"}), Tmux: f, Out: &bytes.Buffer{}}); err == nil {
		t.Fatal("no error")
	}
	callsAre(t, f, "has work")
}

// the record is read where IDFile says, in the state dir
func TestPlanRestoreReadsIDFile(t *testing.T) {
	var asked string
	read := func(p string) ([]byte, error) { asked = p; return []byte(testID), nil }
	planOK(t, PlanIn{Name: "work", Cwd: "/w", Dir: "/st", Restore: true, ReadFile: read})
	if asked != filepath.Join("/st", "work") {
		t.Fatalf("read %q", asked)
	}
}
