// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// cnNow is the fixed clock of the compact-now tests.
var cnNow = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

// cursorFake answers CursorAt from fixed values and records the names it was asked.
type cursorFake struct {
	at    time.Time
	found bool
	err   error
	asked []string
}

func (c *cursorFake) CursorAt(name string) (time.Time, bool, error) {
	c.asked = append(c.asked, name)
	return c.at, c.found, c.err
}

// cnIn is a compact-now run named name, with env as the environment, a Fake where pane %7 is in session work.
func cnIn(t *testing.T, name string, env map[string]string, c *cursorFake) (CompactNowIn, *Fake) {
	t.Helper()
	f := NewFake(map[string]string{"%7": "work"})
	return CompactNowIn{Name: name, Env: func(k string) string { return env[k] }, Tmux: f, Dir: t.TempDir(),
		Now: cnNow, CursorAt: c.CursorAt, Roles: madeUp}, f
}

func markerLeft(in CompactNowIn, name string) bool {
	_, err := os.Stat(MarkerFile(in.Dir, name))
	return err == nil
}

// N1: outside tmux with no NAME: exit 2, the cursor is not read, no marker.
func TestCompactNowOutsideTmuxNoName(t *testing.T) {
	c := &cursorFake{at: cnNow, found: true}
	in, f := cnIn(t, "", nil, c)
	out, err := CompactNow(in)
	if err != nil || out.Code != 2 || !strings.Contains(out.Message, "not in tmux and no NAME") {
		t.Fatalf("got %+v, %v", out, err)
	}
	if len(c.asked) != 0 || len(f.Calls()) != 0 {
		t.Fatalf("read %v, tmux %v: want nothing", c.asked, f.Calls())
	}
}

// N2: no cursor note: refused (exit 1) with the text compact-refused naming the cursor key, no marker.
func TestCompactNowNoCursorRefused(t *testing.T) {
	c := &cursorFake{}
	in, _ := cnIn(t, "work", nil, c)
	out, err := CompactNow(in)
	if err != nil || out.Code != 1 || out.Message != "compact-now: refused: pos/work was not written in the last 10m0s; write it (where the work stands and the next step), then run this again" {
		t.Fatalf("got %+v, %v", out, err)
	}
	if markerLeft(in, "work") {
		t.Fatal("a marker was left")
	}
}

// N3: a fresh cursor: queued (exit 0), the marker left, the queued line said.
func TestCompactNowFreshCursorQueued(t *testing.T) {
	c := &cursorFake{at: cnNow.Add(-time.Minute), found: true}
	in, _ := cnIn(t, "work", nil, c)
	out, err := CompactNow(in)
	if err != nil || out.Code != 0 || out.Message != "compact-now: queued for work: when this turn ends, /compact (with hooks.compact clear: /clear and /resume-made-up work instead)" {
		t.Fatalf("got %+v, %v", out, err)
	}
	if !markerLeft(in, "work") || len(c.asked) != 1 || c.asked[0] != "work" {
		t.Fatalf("marker %v, asked %v", markerLeft(in, "work"), c.asked)
	}
}

// The default roles: the cursor key under cursor/, and nothing typed after /clear (no resume command).
func TestCompactNowDefaultRoles(t *testing.T) {
	for _, c := range []struct {
		cursor *cursorFake
		want   CompactNowOut
	}{
		{&cursorFake{}, CompactNowOut{1, "compact-now: refused: cursor/work was not written in the last 10m0s; write it (where the work stands and the next step), then run this again"}},
		{&cursorFake{at: cnNow, found: true}, CompactNowOut{0, "compact-now: queued for work: when this turn ends, /compact (with hooks.compact clear: /clear instead)"}},
	} {
		in, _ := cnIn(t, "work", nil, c.cursor)
		in.Roles = system.Roles{}
		if out, err := CompactNow(in); err != nil || out != c.want {
			t.Errorf("got %+v, %v, want %+v", out, err, c.want)
		}
	}
	if CursorKeyOf(system.Roles{}, "work") != "cursor/work" || CursorKeyOf(madeUp, "work") != "pos/work" {
		t.Errorf("cursor keys %q %q", CursorKeyOf(system.Roles{}, "work"), CursorKeyOf(madeUp, "work"))
	}
}

// N4: a NAME that breaks the rule: exit 2, the cursor is not read, nothing written.
func TestCompactNowBadName(t *testing.T) {
	for _, name := range []string{"../x", "-x", "a b", strings.Repeat("a", 65)} {
		c := &cursorFake{at: cnNow, found: true}
		in, _ := cnIn(t, name, nil, c)
		out, err := CompactNow(in)
		if err != nil || out.Code != 2 || !strings.Contains(out.Message, "bad name") || len(c.asked) != 0 {
			t.Fatalf("%q: got %+v, %v, asked %v", name, out, err, c.asked)
		}
		if ents, _ := os.ReadDir(in.Dir); len(ents) != 0 {
			t.Fatalf("%q: wrote %v", name, ents)
		}
	}
}

// N5: a cursor read that fails: refused (exit 1) with the error, no marker.
func TestCompactNowReadFailsRefused(t *testing.T) {
	c := &cursorFake{at: cnNow, found: true, err: errors.New("socket says no")}
	in, _ := cnIn(t, "work", nil, c)
	out, err := CompactNow(in)
	if err != nil || out.Code != 1 || !strings.Contains(out.Message, "refused") || !strings.Contains(out.Message, "socket says no") {
		t.Fatalf("got %+v, %v", out, err)
	}
	if markerLeft(in, "work") {
		t.Fatal("a marker was left")
	}
}

// N6: NAME defaults to the tmux session of $TMUX_PANE.
func TestCompactNowNameFromTmuxPane(t *testing.T) {
	c := &cursorFake{at: cnNow, found: true}
	in, f := cnIn(t, "", map[string]string{"TMUX_PANE": "%7"}, c)
	out, err := CompactNow(in)
	if err != nil || out.Code != 0 || len(c.asked) != 1 || c.asked[0] != "work" || !markerLeft(in, "work") {
		t.Fatalf("got %+v, %v, asked %v", out, err, c.asked)
	}
	if got := f.String(); got != "session-of %7" {
		t.Fatalf("tmux calls %q", got)
	}
}

// N6: inside tmux, a pane tmux does not name: exit 2, nothing read.
func TestCompactNowTmuxFailsExit2(t *testing.T) {
	c := &cursorFake{at: cnNow, found: true}
	in, _ := cnIn(t, "", map[string]string{"TMUX_PANE": "%9"}, c)
	out, err := CompactNow(in)
	if err != nil || out.Code != 2 || len(c.asked) != 0 {
		t.Fatalf("got %+v, %v, asked %v", out, err, c.asked)
	}
}

// N7: a cursor older than cursor_fresh does not count; one exactly that old does; cursor_fresh comes from the settings.
func TestCompactNowStaleCursorRefused(t *testing.T) {
	for _, tc := range []struct {
		fresh string
		age   time.Duration
		code  int
	}{
		{"", 10*time.Minute + time.Second, 1},
		{"", 10 * time.Minute, 0},
		{"30s", time.Minute, 1},
		{"2h", time.Hour, 0},
		{"", -time.Minute, 0},                    // a clock a minute ahead: still fresh
		{"", -(10*time.Minute + time.Second), 1}, // stamped beyond cursor_fresh ahead: a clock to fix, refused
	} {
		c := &cursorFake{at: cnNow.Add(-tc.age), found: true}
		in, _ := cnIn(t, "work", nil, c)
		in.Settings = config.Session{CursorFresh: tc.fresh}
		out, err := CompactNow(in)
		if err != nil || out.Code != tc.code || markerLeft(in, "work") != (tc.code == 0) {
			t.Fatalf("fresh %q age %v: got %+v, %v, marker %v", tc.fresh, tc.age, out, err, markerLeft(in, "work"))
		}
	}
}

// N7: a deleted cursor is not found (the port answers found false): refused.
func TestCompactNowDeletedCursorRefused(t *testing.T) {
	c := &cursorFake{at: cnNow, found: false}
	in, _ := cnIn(t, "work", nil, c)
	if out, err := CompactNow(in); err != nil || out.Code != 1 || markerLeft(in, "work") {
		t.Fatalf("got %+v, %v", out, err)
	}
}

// A marker that cannot be written: exit 1 and the error.
func TestCompactNowMarkerWriteFails(t *testing.T) {
	c := &cursorFake{at: cnNow, found: true}
	in, _ := cnIn(t, "work", nil, c)
	file := in.Dir + "/file"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	in.Dir = file + "/session" // under a file: no directory can be made
	if out, err := CompactNow(in); err == nil || out.Code != 1 {
		t.Fatalf("got %+v, %v", out, err)
	}
}
