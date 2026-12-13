// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// chatlog kv lock|unlock PREFIX [--project P] (docs/kv-lock.md section 3): through the server, as kv inc does; the texts
// are the contract's.
func TestKVLockCommands(t *testing.T) {
	ctx := store.WithOwn(context.Background(), "p") // the test's own project, read before anything is written there
	dir, st := ownStore(t)
	defer st.Close()
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	defer hs.Close()
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		root := &cli.Command{Name: "chatlog", Writer: &out, ErrWriter: &out,
			Flags: []cli.Flag{&cli.StringFlag{Name: "data-dir"}, &cli.StringFlag{Name: "socket"}}, Commands: []*cli.Command{kvCmd()}}
		err := root.Run(ctx, append([]string{"chatlog", "--data-dir", dir, "--socket", sock, "kv"}, args...))
		return out.String(), err
	}
	// rows is every row of key in the scope a write of it from project p lands in, oldest first.
	rows := func(p, key string) []store.KV {
		t.Helper()
		out, _, err := st.KVRowsSince(ctx, p, key, time.Time{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	step := func(want string, args ...string) {
		t.Helper()
		if out, err := run(args...); err != nil || out != want {
			t.Fatalf("%v: %v %q, want %q", args, err, out, want)
		}
	}

	// without --project the lock is a global note, written from the current directory's project
	step("locked island: global/lock/island = append\n", "lock", "island/")
	if r := rows("p", "global/lock/island"); len(r) != 1 || r[0].Value != "append" {
		t.Fatalf("lock: %+v", r)
	}
	step("island is already locked (global/lock/island)\n", "lock", "island")
	if r := rows("p", "global/lock/island"); len(r) != 1 {
		t.Fatalf("lock again wrote a row: %+v", r)
	}
	step("unlocked island (global/lock/island deleted; its history stays)\n", "unlock", "island/")
	if r := rows("p", "global/lock/island"); len(r) != 2 || r[1].DeletedAt == nil {
		t.Fatalf("unlock: %+v", r)
	}
	if out, err := run("unlock", "island"); err == nil || err.Error() != "island is not locked: no global/lock/island = append" {
		t.Fatalf("unlock of what is not locked: %v %q", err, out)
	}

	// --project: the project's own note
	if _, err := st.KVWrite(ctx, "p", map[string]string{"seed/p": "x"}, nil); err != nil { // p is a project the store knows
		t.Fatal(err)
	}
	step("locked island: lock/island = append\n", "lock", "--project", "p", "island")
	if r := rows("p", "lock/island"); len(r) != 1 || r[0].Value != "append" {
		t.Fatalf("project lock: %+v", r)
	}
	step("unlocked island (lock/island deleted; its history stays)\n", "unlock", "--project", "p", "island")

	// a lock key holding another value (written past the CLI) is turned into a lock
	if _, err := st.KVWrite(ctx, "p", map[string]string{"global/lock/sea": "off"}, nil); err != nil {
		t.Fatal(err)
	}
	step("locked sea: global/lock/sea = append\n", "lock", "sea")
	if r := rows("p", "global/lock/sea"); len(r) != 2 || r[1].Value != "append" {
		t.Fatalf("lock over off: %+v", r)
	}

	for _, bad := range [][]string{{"lock"}, {"lock", ""}, {"lock", "lock/x"}, {"lock", "a", "b"}, {"unlock"}, {"unlock", "lock/x"}, {"unlock", "a", "b"}} {
		args := append([]string{bad[0], "--project", "p"}, bad[1:]...)
		if out, err := run(args...); err == nil {
			t.Errorf("%q: accepted: %q", bad, out)
		} else if len(bad) != 2 && !strings.Contains(err.Error(), "chatlog kv "+bad[0]+" PREFIX") { // one argument: Key's own refusal, not the usage
			t.Errorf("%q: the error names no usage: %v", bad, err)
		}
	}
	if r := rows("p", "lock/lock/x"); len(r) != 0 { // what a refused "lock --project p lock/x" would have written
		t.Fatalf("a refused lock wrote: %+v", r)
	}
}
