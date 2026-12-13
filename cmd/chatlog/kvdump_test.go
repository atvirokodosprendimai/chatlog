// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// A dump names the project its read was for: a --project relative to the workspace is read from the current
// directory's project, by the read and by the dump's key lookup alike, so the dump writes the sibling's whole key.
func TestKVDumpKeyReadsARelativeProjectAsTheReadDoes(t *testing.T) {
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(ws, "a"), filepath.Join(ws, "b")
	for _, d := range []string{a, b} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	_, st := ownStore(t)
	defer st.Close()
	keyA, keyB := strings.Repeat("a1", 20), strings.Repeat("b2", 20)
	st.PutRootKey(a, keyA)
	st.PutRootKey(b, keyB)
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	defer hs.Close()
	for _, c := range []struct{ project, want string }{{"../b", keyB}, {"", keyA}, {"*", ""}} {
		if got := dumpKey(context.Background(), api.NewClient(sock), api.KVReadRequest{Project: c.project, Cwd: a}); got != c.want {
			t.Errorf("--project %q from %s: key %q, want %q", c.project, a, got, c.want)
		}
	}
}
