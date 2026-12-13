// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/urfave/cli/v3"
)

// runSeen runs `chatlog hook seen ARGS` in process and returns what it printed and its exit code.
func runSeen(t *testing.T, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	root := &cli.Command{Name: "chatlog", Writer: &out, ErrWriter: &out, ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Commands: []*cli.Command{{Name: "hook", Commands: []*cli.Command{hookSeenCmd(hookSeenIn{})}}}}
	err := root.Run(context.Background(), append([]string{"chatlog", "hook", "seen"}, args...))
	var ec cli.ExitCoder
	switch {
	case err == nil:
		return out.String(), 0
	case errors.As(err, &ec):
		return out.String(), ec.ExitCode()
	}
	t.Fatalf("not an exit code: %v", err)
	return "", -1
}

// The command end to end, offline: a made-up transcript (testdata/seen/in.jsonl: two delivered refusals, one of them a
// subagent's, an api copy, the model's own words and a stdout echo) in, the next message's N out: 3.
func TestHookSeenPrintsTheNextCount(t *testing.T) {
	in := filepath.Join("testdata", "seen", "in.jsonl")
	if got, code := runSeen(t, "--transcript", in, "--marker", "chatlog gate act:"); got != "3\n" || code != 0 {
		t.Fatalf("got %q exit %d, want 3 exit 0", got, code)
	}
	if got, code := runSeen(t, "--transcript", filepath.Join(t.TempDir(), "none.jsonl"), "--marker", "x"); got != "1\n" || code != 0 {
		t.Fatalf("no transcript: got %q exit %d, want 1 exit 0", got, code)
	}
	for _, args := range [][]string{{"--marker", "x"}, {"--transcript", in}, {"--transcript", in, "--marker", "x", "extra"}} {
		if _, code := runSeen(t, args...); code != 2 {
			t.Fatalf("%v: exit %d, want 2", args, code)
		}
	}
	dir := t.TempDir() // a directory is no file: unreadable, exit 1
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if _, code := runSeen(t, "--transcript", dir, "--marker", "x"); code != 1 {
		t.Fatalf("unreadable: exit %d, want 1", code)
	}
}
