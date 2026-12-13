// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/session"
)

// sessionRun runs `chatlog --data-dir DIR session ARGS...` on a Fake tmux in cwd /w with env, and says whether the
// server starter ran before the tmux port was taken.
func sessionRun(t *testing.T, env map[string]string, args ...string) (f *session.Fake, started, startedFirst bool, out string, err error) {
	t.Helper()
	f = session.NewFake(nil)
	d := sessionDeps{
		startServer: func(*cli.Command) { started = true },
		tmux:        func(*cli.Command) session.Tmux { startedFirst = started; return f },
		getwd:       func() (string, error) { return "/w", nil },
		env:         func(k string) string { return env[k] },
		readFile:    os.ReadFile,
	}
	var buf bytes.Buffer
	root := &cli.Command{Name: "chatlog", Writer: &buf, ErrWriter: &buf,
		ExitErrHandler: func(context.Context, *cli.Command, error) {}, // the test reads the exit code from err
		Flags:          []cli.Flag{&cli.StringFlag{Name: "data-dir"}},
		Commands:       []*cli.Command{sessionCmdWith(config.File{}, d)}}
	err = root.Run(context.Background(), append([]string{"chatlog", "--data-dir", t.TempDir(), "session"}, args...))
	return f, started, startedFirst, buf.String(), err
}

// S16: the server starter runs, before tmux.
func TestSessionCmdStartsServerFirst(t *testing.T) {
	f, started, first, out, err := sessionRun(t, nil, "start", "work")
	if err != nil || !started || !first {
		t.Fatalf("err %v, started %v, before tmux %v\n%s", err, started, first, out)
	}
	if got := f.Calls(); !slices.Equal(got, []string{"has work", "new work dir=/w exec claude -n work", "attach work"}) {
		t.Fatalf("calls:\n%s", f)
	}
}

// S4 at the command: a bad NAME exits 2 with the rule, and nothing starts.
func TestSessionCmdBadNameExits2(t *testing.T) {
	f, started, _, _, err := sessionRun(t, nil, "start", "a b")
	var ec cli.ExitCoder
	if !errors.As(err, &ec) || ec.ExitCode() != 2 || !strings.Contains(err.Error(), session.NameRule) {
		t.Fatalf("err = %v, want exit 2 with the rule", err)
	}
	if started || len(f.Calls()) > 0 {
		t.Fatalf("started %v, calls %q", started, f.Calls())
	}
}

// S13, S14, S15 through the command line: --wake, $TMUX, the words after --.
func TestSessionCmdWakeInsideExtra(t *testing.T) {
	f, _, _, _, err := sessionRun(t, map[string]string{"TMUX": "/tmp/tmux-1/default,1,0"}, "start", "--wake", "work", "--", "--model", "x")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"has work", "new work dir=/w exec claude -n work --model x", "switch work"} // no resume command set: nothing typed
	if got := f.Calls(); !slices.Equal(got, want) {
		t.Fatalf("calls:\n%s", f)
	}
}

// `start -- ARG`: no NAME (the folder's), ARG goes to claude.
func TestSessionCmdDashDashWithoutName(t *testing.T) {
	f, _, _, _, err := sessionRun(t, nil, "restore", "--", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Calls(); len(got) < 2 || got[1] != "new w dir=/w exec claude -n w hello" {
		t.Fatalf("calls:\n%s", f)
	}
}

func TestSessionCmdTwoNamesExits2(t *testing.T) {
	_, started, _, _, err := sessionRun(t, nil, "start", "a", "b")
	var ec cli.ExitCoder
	if !errors.As(err, &ec) || ec.ExitCode() != 2 || started {
		t.Fatalf("err = %v, started %v", err, started)
	}
}
