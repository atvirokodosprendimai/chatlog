// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"

	"path/filepath"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// TestClientHookTellsNoServerApart: only no listener, a 404, a 400 (refused before any hook ran) and a connection
// closed before any answer are ErrNoHookServer (the caller then handles the event itself); a server that may have the
// event is a plain error.
func TestClientHookTellsNoServerApart(t *testing.T) {
	cases := []struct {
		name     string
		serve    func(t *testing.T, sock string) // nil: no socket file at all
		block    bool                            // the server takes the request and holds it; the test then cancels
		noServer bool                            // the error must wrap ErrNoHookServer
		ok       bool                            // no error, and Out is "OUT\n"
	}{
		{name: "no socket", noServer: true},
		{name: "404", serve: hookHandler(http.NotFoundHandler()), noServer: true},
		{name: "closed before any answer", serve: closeEach, noServer: true},
		{name: "400 (refused before any hook ran)", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `json: unknown field "future"`, http.StatusBadRequest)
		})), noServer: true},
		{name: "200", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(HookAnswer{Out: "OUT\n"})
		})), ok: true},
		{name: "500", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "broke", http.StatusInternalServerError)
		}))},
		{name: "bad body", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("not json"))
		}))},
		{name: "ctx ended after the server took it", block: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sock := filepath.Join(testenv.SockDir(t), "s.sock")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.serve != nil {
				tc.serve(t, sock)
			}
			if tc.block { // the ctx ends only once the server holds the request: no clock decides it
				took := make(chan struct{}, 1)
				blockHook(took)(t, sock)
				go func() { <-took; cancel() }()
			}
			c := NewClient(sock)
			revived := false
			c.Revive = func() { revived = true }
			ans, err := c.Hook(ctx, HookRequest{Event: "Stop", Input: json.RawMessage(`{"cwd":"/x"}`)})
			if revived {
				t.Error("Hook revived a server; a hook never starts one")
			}
			if tc.ok {
				if err != nil || ans.Out != "OUT\n" {
					t.Fatalf("Hook = %q, %v; want \"OUT\\n\", nil", ans.Out, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Hook = %q, nil; want an error", ans.Out)
			}
			if got := errors.Is(err, ErrNoHookServer); got != tc.noServer {
				t.Fatalf("errors.Is(%v, ErrNoHookServer) = %v, want %v", err, got, tc.noServer)
			}
		})
	}
}

// hookHandler serves h on a unix socket at sock until the test ends.
func hookHandler(h http.Handler) func(t *testing.T, sock string) {
	return func(t *testing.T, sock string) {
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: h}
		go srv.Serve(ln)
		t.Cleanup(func() { srv.Close() })
	}
}

// closeEach accepts every connection and closes it unanswered, as an ssh -R socket whose far end is down does.
func closeEach(t *testing.T, sock string) {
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
}

// blockHook takes the request, says so on took, and answers only when the test ends.
func blockHook(took chan<- struct{}) func(t *testing.T, sock string) {
	return func(t *testing.T, sock string) {
		release := make(chan struct{})
		hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case took <- struct{}{}:
			default:
			}
			<-release
		}))(t, sock)
		t.Cleanup(func() { close(release) }) // before the server's Close: the handler returns first
	}
}

// An older client (a HookAnswer without first_runs) decodes a newer server's answer without error: the field is dropped,
// Out is kept, and the call goes on with no help shown.
func TestHookAnswerFirstRunsIgnoredByAnOlderClient(t *testing.T) {
	b, err := json.Marshal(HookAnswer{Out: "OUT\n", FirstRuns: []FirstRun{{Tool: "mytool", Argv: [][]string{{"mytool", "--help"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Out string `json:"out"`
	}
	if err := json.Unmarshal(b, &old); err != nil || old.Out != "OUT\n" {
		t.Fatalf("an older client: %+v, %v (answer %s)", old, err, b)
	}
}
