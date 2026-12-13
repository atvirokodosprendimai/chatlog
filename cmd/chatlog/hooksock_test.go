// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// hookSock is a socket path in testenv.SockDir: a unix socket path must stay under 104 bytes, which t.TempDir() does
// not on macOS.
func hookSock(t *testing.T) string {
	t.Helper()
	return filepath.Join(testenv.SockDir(t), "s.sock")
}

// serveHookSock serves h on a unix socket at sock until the test ends.
func serveHookSock(t *testing.T, sock string, h http.Handler) {
	t.Helper()
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
}

// hookInput is one PostToolUseFailure as Claude Code writes it, its cwd the repository this test runs in; the '<' and
// '&' prove the input reaches the server as written, not escaped.
func hookInput(t *testing.T) (in []byte, root string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root = project.Root(wd)
	cwd, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	in = fmt.Appendf(nil, `{"session_id":"hsc-s1","hook_event_name":"PostToolUseFailure","cwd":%s,"tool_name":"Bash",`+
		`"tool_input":{"command":"a < b && false"},"error":"exit 1 <oops> & more"}`, cwd)
	return in, root
}

// runHook runs `chatlog --data-dir dir --socket sock hook PostToolUseFailure` with in on stdin, and returns stdout; the
// process's environment and clock, as main gives them.
func runHook(ctx context.Context, t *testing.T, dir, sock string, in []byte) string {
	t.Helper()
	return runHookAs(ctx, t, hookRun{Dir: dir, Sock: sock, Input: in, Event: "PostToolUseFailure",
		Cmd: hookCmdIn{Env: os.Getenv, Now: time.Now}})
}

// hookRun is one `chatlog --data-dir Dir --socket Sock hook Event` with Input on stdin, the command made from Cmd.
type hookRun struct {
	Dir, Sock, Event string
	Input            []byte
	Cmd              hookCmdIn
}

// runHookAs runs r and returns stdout.
func runHookAs(ctx context.Context, t *testing.T, r hookRun) string {
	t.Helper()
	var out bytes.Buffer
	root := &cli.Command{Name: "chatlog", Reader: bytes.NewReader(r.Input), Writer: &out, ErrWriter: &out,
		Flags:    []cli.Flag{&cli.StringFlag{Name: "data-dir"}, &cli.StringFlag{Name: "socket"}},
		Commands: []*cli.Command{hookCmd(r.Cmd)}}
	if err := root.Run(ctx, []string{"chatlog", "--data-dir", r.Dir, "--socket", r.Sock, "hook", r.Event}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// localEvents is how many hook events the local store in dir holds; -1 when there is no store at all.
func localEvents(t *testing.T, dir string) int {
	t.Helper()
	p := filepath.Join(dir, "chatlog.db")
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		return -1
	}
	st, err := store.OpenWith(p, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	evs, err := st.Events(context.Background(), "", 100)
	if err != nil {
		t.Fatal(err)
	}
	return len(evs)
}

// A server that answers takes the whole event: its answer is printed as is, the local store is never opened.
func TestHookForwardsToServer(t *testing.T) {
	t.Setenv("CHATLOG_PROJECT", "")
	t.Setenv("CHATLOG_KNOW_HOOK", "hsc-know")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "hsc-entry")
	sock, dir := hookSock(t), t.TempDir()
	in, root := hookInput(t)
	want, err := project.RootCommit(root)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []api.HookRequest
	serveHookSock(t, sock, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != api.HookPath {
			http.NotFound(w, r)
			return
		}
		var req api.HookRequest
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		got = append(got, req)
		mu.Unlock()
		json.NewEncoder(w).Encode(api.HookAnswer{Out: "FROM-SERVER\n"})
	}))
	out := runHook(context.Background(), t, dir, sock, in)
	if out != "FROM-SERVER\n" {
		t.Fatalf("stdout = %q, want the server's answer %q", out, "FROM-SERVER\n")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("the server got %d requests, want 1", len(got))
	}
	r := got[0]
	if r.Event != "PostToolUseFailure" || r.Project != want || r.KnowHook != "hsc-know" || r.Entrypoint != "hsc-entry" {
		t.Errorf("request = event %q project %q know_hook %q entrypoint %q, want PostToolUseFailure %q hsc-know hsc-entry",
			r.Event, r.Project, r.KnowHook, r.Entrypoint, want)
	}
	if !bytes.Equal(r.Input, in) {
		t.Errorf("input = %s\nwant    %s", r.Input, in)
	}
	if n := localEvents(t, dir); n != -1 {
		t.Errorf("the local store exists with %d events; a forwarded event must not open it", n)
	}
}

// No server took the event (no socket, a server without /hook, a server that refused the request before any hook ran,
// a connection closed before any answer): the local store handles it, once, as before.
func TestHookFallsBackLocal(t *testing.T) {
	t.Setenv("CHATLOG_PROJECT", "")
	in, _ := hookInput(t)
	for name, serve := range map[string]func(t *testing.T, sock string){
		"no socket": func(*testing.T, string) {},
		"404":       func(t *testing.T, sock string) { serveHookSock(t, sock, http.NotFoundHandler()) },
		"400": func(t *testing.T, sock string) {
			serveHookSock(t, sock, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, `json: unknown field "future"`, http.StatusBadRequest)
			}))
		},
		"closed before any answer": func(t *testing.T, sock string) {
			ln, err := net.Listen("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ln.Close() })
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					c.Close()
				}
			}()
		},
	} {
		t.Run(name, func(t *testing.T) {
			sock, dir := hookSock(t), t.TempDir()
			serve(t, sock)
			runHook(context.Background(), t, dir, sock, in)
			if n := localEvents(t, dir); n != 1 {
				t.Errorf("local events = %d, want the event recorded locally once", n)
			}
		})
	}
}

// A server that has the request but does not answer it (the bound passed after sending, or it failed with a 500):
// nothing printed, the local store not written (one event, one handling), the miss in hooks.log.
func TestHookServerHadIt(t *testing.T) {
	t.Setenv("CHATLOG_PROJECT", "")
	in, _ := hookInput(t)
	for _, name := range []string{"bound passed after sending", "500"} {
		t.Run(name, func(t *testing.T) {
			sock, dir := hookSock(t), t.TempDir()
			release, took := make(chan struct{}), make(chan struct{}, 1)
			serveHookSock(t, sock, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case took <- struct{}{}:
				default:
				}
				if name == "500" {
					http.Error(w, "panic in the hook", http.StatusInternalServerError)
					return
				}
				<-release
			}))
			t.Cleanup(func() { close(release) }) // runs before the server's Close: the handler returns first
			// the caller's ctx ends only once the server holds the request: no clock decides what this test sees
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan string, 1)
			go func() { done <- runHook(ctx, t, dir, sock, in) }()
			<-took
			if name != "500" {
				cancel()
			}
			if out := <-done; out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			if n := localEvents(t, dir); n != -1 {
				t.Errorf("the local store exists with %d events; a sent event must not be recorded twice", n)
			}
			log, _ := os.ReadFile(hook.LogPath(dir))
			if !strings.Contains(string(log), "forwarded, no answer") {
				t.Errorf("hooks.log = %q, want the forwarded miss", log)
			}
		})
	}
}
