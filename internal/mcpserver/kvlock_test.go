// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// kv_write never removes a lock (docs/kv-lock.md section 3): a del of a lock key, or a set of one to anything but
// "append", is refused before the write with the contract's text, naming the CLI command; adding a lock passes.
func TestKVLockChangeRefusedByKVWrite(t *testing.T) {
	ctx := store.WithOwn(context.Background(), "p") // the server's own project, new to the store
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	srv := newServerFor(api.NewClient(sock), "test", project.ID{Key: "p", Name: "here"})
	rows := func(key string) []store.KV {
		t.Helper()
		out, _, err := st.KVRowsSince(ctx, "p", key, time.Time{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"del of a global lock": {map[string]any{"project": "p", "del": []any{"global/lock/x"}},
			`kv_write: del "global/lock/x": a lock is removed only through the CLI: chatlog kv unlock x`},
		"del of a project lock": {map[string]any{"project": "p", "del": []any{"lock/x"}},
			`kv_write: del "lock/x": a lock is removed only through the CLI: chatlog kv unlock --project p x`},
		"del of a project lock, this server's project": {map[string]any{"del": []any{"lock/x/y"}},
			`kv_write: del "lock/x/y": a lock is removed only through the CLI: chatlog kv unlock --project here x/y`},
		"set of a lock to off": {map[string]any{"project": "p", "set": map[string]any{"a/b": "v", "global/lock/x": "off"}},
			`kv_write: set "global/lock/x": a lock key holds only "append", got "off"; remove a lock through the CLI: chatlog kv unlock x`},
		"two lock keys, the first in key order": {map[string]any{"project": "p", "set": map[string]any{"lock/b": "no"}, "del": []any{"lock/c", "global/lock/a"}},
			`kv_write: del "global/lock/a": a lock is removed only through the CLI: chatlog kv unlock a`},
	} {
		for range 3 { // the same answer each time: the order is not the map's
			if text, isErr := callTool(t, srv, "kv_write", c.args); !isErr || text != c.want {
				t.Fatalf("%s: %v %q, want %q", name, isErr, text, c.want)
			}
		}
	}
	if r := rows("a/b"); len(r) != 0 {
		t.Fatalf("a refused write wrote: %+v", r)
	}

	// adding a lock passes to the store; a plain set and del are not touched
	if text, isErr := callTool(t, srv, "kv_write", map[string]any{"project": "p", "set": map[string]any{"lock/x": "append", "global/lock/y": "append", "a/b": "off"}}); isErr {
		t.Fatalf("adding locks: %s", text)
	}
	if r := rows("lock/x"); len(r) != 1 || r[0].Value != "append" {
		t.Fatalf("lock/x: %+v", r)
	}
	if r := rows("global/lock/y"); len(r) != 1 || r[0].Value != "append" {
		t.Fatalf("global/lock/y: %+v", r)
	}
	if text, isErr := callTool(t, srv, "kv_write", map[string]any{"project": "p", "del": []any{"a/b"}}); isErr {
		t.Fatalf("a plain del: %s", text)
	}
	if r := rows("a/b"); len(r) != 2 || r[1].DeletedAt == nil {
		t.Fatalf("a/b: %+v", r)
	}
}

// A plain lock/<p> key lives in the caller's project; with no project name known the refusal still says --project,
// never the global command, which would name another lock.
func TestKVLockRefusalOfAProjectLockWithNoNameSaysProject(t *testing.T) {
	err := lockRefusal(api.KVWriteRequest{Del: []string{"lock/x"}}, "")
	if err == nil || err.Error() != `kv_write: del "lock/x": a lock is removed only through the CLI: chatlog kv unlock --project <this project> x` {
		t.Fatalf("got %v", err)
	}
}
