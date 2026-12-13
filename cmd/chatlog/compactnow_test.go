// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/session"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// runCompactNow runs `chatlog compact-now ARGS` on data dir dir, a socket nothing listens on, and an exit handler that
// does not end the test: what it printed and its exit code.
func runCompactNow(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	root := &cli.Command{Name: "chatlog", Writer: &out, ErrWriter: &out,
		Flags:          []cli.Flag{&cli.StringFlag{Name: "data-dir"}, &cli.StringFlag{Name: "socket"}},
		Commands:       []*cli.Command{compactNowCmd(config.File{})},
		ExitErrHandler: func(context.Context, *cli.Command, error) {}}
	err := root.Run(context.Background(), append([]string{"chatlog", "--data-dir", dir, "--socket", filepath.Join(testenv.SockDir(t), "none.sock"), "compact-now"}, args...))
	var ec cli.ExitCoder
	switch {
	case err == nil:
		return out.String(), 0
	case errors.As(err, &ec):
		return out.String() + err.Error(), ec.ExitCode()
	}
	t.Fatalf("not an exit code: %v", err)
	return "", 0
}

// N3, N8: a cursor written in another project, read from the local store when no server answers: queued, the marker left.
func TestCompactNowCommandAnyProjectQueued(t *testing.T) {
	dir, st := ownStore(t)
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "otherproject"), "otherproject", map[string]string{"cursor/work": "doing x, next y"}, nil); err != nil { // the cursor role's default, written by that project's own session
		t.Fatal(err)
	}
	st.Close()
	out, code := runCompactNow(t, dir, "work")
	if code != 0 || out != "compact-now: queued for work: when this turn ends, /compact (with hooks.compact clear: /clear instead)\n" {
		t.Fatalf("exit %d: %q", code, out)
	}
	if _, err := os.Stat(session.MarkerFile(session.Dir(dir), "work")); err != nil {
		t.Fatalf("no marker: %v", err)
	}
}

// N2: no cursor in the store: refused (exit 1), no marker.
func TestCompactNowCommandNoCursorRefused(t *testing.T) {
	dir, st := ownStore(t)
	st.Close()
	out, code := runCompactNow(t, dir, "work")
	if code != 1 || !strings.Contains(out, "refused: cursor/work") {
		t.Fatalf("exit %d: %q", code, out)
	}
	if _, err := os.Stat(session.MarkerFile(session.Dir(dir), "work")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a marker: %v", err)
	}
}

// N4: a bad NAME: exit 2.
func TestCompactNowCommandBadName(t *testing.T) {
	if out, code := runCompactNow(t, t.TempDir(), "../x"); code != 2 || !strings.Contains(out, "bad name") {
		t.Fatalf("exit %d: %q", code, out)
	}
}

// N7, N8: the store read: the newest live write of any project counts; a deleted cursor does not; the key is the
// store's cursor role (a made-up prefix here) + the name.
func TestCompactNowStoreCursorAt(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	db := filepath.Join(dir, "chatlog.db")
	before := time.Now().Add(-time.Second)
	if _, err := st.KVWrite(store.WithOwn(ctx, "p"), "p", map[string]string{"global/system/cursor": "mark/"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"p", "q"} {
		if _, err := st.KVWrite(store.WithOwn(ctx, p), p, map[string]string{"mark/work": "state of " + p, "cursor/other": "x"}, nil); err != nil { // each its own session's
			t.Fatal(err)
		}
	}
	if _, err := st.KVWrite(ctx, "p", map[string]string{"mark/gone": "x"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(ctx, "p", nil, []string{"mark/gone"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	for _, c := range []struct {
		name  string
		found bool
	}{{"work", true}, {"gone", false}, {"other", false}} {
		at, found, err := storeCursorAt(ctx, db, c.name, io.Discard)
		if err != nil || found != c.found || found && at.Before(before) {
			t.Errorf("%s: %v %v %v, want found %v", c.name, at, found, err, c.found)
		}
	}
}

// N2: no store file: not found, and no store file is made.
func TestCompactNowStoreMissingNotCreated(t *testing.T) {
	db := filepath.Join(t.TempDir(), "chatlog.db")
	if _, found, err := storeCursorAt(context.Background(), db, "work", io.Discard); err != nil || found {
		t.Fatalf("found %v, %v", found, err)
	}
	if _, err := os.Stat(db); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a store file was made: %v", err)
	}
}
