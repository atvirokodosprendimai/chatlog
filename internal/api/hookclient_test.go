// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestClientHookTellsNoServerApart: only no listener, a 404 and a connection closed before any answer are
// ErrNoHookServer (the caller then handles the event itself); a server that may have the event is a plain error.
func TestClientHookTellsNoServerApart(t *testing.T) {
	cases := []struct {
		name     string
		serve    func(t *testing.T, sock string) // nil: no socket file at all
		bound    time.Duration                   // 0: no deadline of the test's own
		noServer bool                            // the error must wrap ErrNoHookServer
		ok       bool                            // no error, and Out is "OUT\n"
	}{
		{name: "no socket", noServer: true},
		{name: "404", serve: hookHandler(http.NotFoundHandler()), noServer: true},
		{name: "closed before any answer", serve: closeEach, noServer: true},
		{name: "200", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(HookAnswer{Out: "OUT\n"})
		})), ok: true},
		{name: "500", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "broke", http.StatusInternalServerError)
		}))},
		{name: "bad body", serve: hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("not json"))
		}))},
		{name: "bound passed after sending", serve: blockHook, bound: 100 * time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := os.MkdirTemp("/tmp", "hsc") // a unix socket path stays under 104 bytes: never t.TempDir()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(d) })
			sock := filepath.Join(d, "s.sock")
			if tc.serve != nil {
				tc.serve(t, sock)
			}
			c := NewClient(sock)
			revived := false
			c.Revive = func() { revived = true }
			ctx := context.Background()
			if tc.bound > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.bound)
				defer cancel()
			}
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

// blockHook takes the request and answers only when the test ends.
func blockHook(t *testing.T, sock string) {
	release := make(chan struct{})
	hookHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))(t, sock)
	t.Cleanup(func() { close(release) }) // before the server's Close: the handler returns first
}
