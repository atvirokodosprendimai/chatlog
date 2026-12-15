// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
)

// A session whose environment has no id cannot see a per-session wake (<sit><g>/armed/<S>): wake done and wake --dump say
// so on stderr, in one line that names the key to write by hand, instead of "no wake is owed" alone. The environment is an
// env func, not the process's: the same run with a hex id says nothing.
func TestWakeSaysWhenTheSessionIsNotInTheEnvironment(t *testing.T) {
	h, d := wakeHome(t)
	proj := strings.Repeat("e1", 20) // a made-up key
	if out, err := h.chatlog(d, "", "wake", "load", h.path("list.txt")); err != nil {
		t.Fatalf("load: %v\n%s", err, out)
	}
	dir := h.path("dump")
	if out, err := h.chatlog(d, "", "wake", "--project", proj, "--dump", dir); err != nil {
		t.Fatalf("dump: %v\n%s", err, out)
	}
	run := func(env string, args ...string) (stderr string, err error) {
		var so, se bytes.Buffer
		root := &cli.Command{Name: "chatlog", Writer: &so, ErrWriter: &se,
			ExitErrHandler: func(context.Context, *cli.Command, error) {},
			Flags:          []cli.Flag{&cli.StringFlag{Name: "data-dir"}},
			Commands:       []*cli.Command{wakeCmd(config.File{}, func(string) string { return env })}}
		err = root.Run(context.Background(), append([]string{"chatlog", "--data-dir", h.path("d"), "wake"}, args...))
		return se.String(), err
	}
	check := func(what, got string) {
		t.Helper()
		for _, w := range []string{"CLAUDE_CODE_SESSION_ID", "sit/<g>/armed/<S>", "sit/<g>/done/<first 8 of the session id>"} {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q missing from stderr %q", what, w, got)
			}
		}
		if strings.Count(strings.TrimSpace(got), "\n") != 0 {
			t.Errorf("%s: one line wanted, got %q", what, got)
		}
	}
	got, err := run("", "done", "--project", proj, "--dir", dir, "LOADED x")
	if err != nil {
		t.Fatalf("done keeps its exit code: %v", err)
	}
	check("done, no session", got)
	got, err = run("", "--project", proj, "--dump", h.path("dump2"))
	if err != nil {
		t.Fatalf("dump: %v", err)
	}
	check("dump, no session", got)
	got, err = run("not a hex id", "done", "--project", proj, "--dir", dir, "LOADED x")
	if err != nil {
		t.Fatalf("done, odd id: %v", err)
	}
	check("done, id with no segment", got)
	for _, args := range [][]string{{"done", "--project", proj, "--dir", dir, "LOADED x"}, {"--project", proj, "--dump", h.path("dump3")}} {
		if got, err := run("0a1b2c3d-1111-2222-3333-444455556666", args...); err != nil || got != "" {
			t.Errorf("%v with a hex id: stderr %q, err %v: nothing to say", args, got, err)
		}
	}
}
