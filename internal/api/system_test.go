// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// The roles a server part (System) and a socket client (SystemRoles) read are the same: a fresh store reads every
// default; a global system/ note written with a plain kv write is read, its body as the text; a project's own system/
// note is not.
func TestSystemAndSystemRolesReadGlobalNotes(t *testing.T) {
	ctx := context.Background()
	srv, st := server(t)
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	for _, c := range []struct {
		name  string
		write string
		want  map[string]string // role -> value
		text  string
	}{
		{"fresh", "", map[string]string{"hooks": "hook/", "wake": "wake/"}, ""},
		{"written", `{"project":"p","set":{"global/system/hooks":"hk/","global/system/text/demo":"head","system/wake":"pw/"},"body":{"global/system/text/demo":"the text"}}`,
			map[string]string{"hooks": "hk/", "wake": "wake/"}, "the text"},
	} {
		if c.write != "" {
			if code, body := postOwn(t, srv, "p", "/kv/write", c.write); code != 200 {
				t.Fatalf("%s: write %d %s", c.name, code, body)
			}
		}
		server, err := System(ctx, st)
		if err != nil {
			t.Fatal(err)
		}
		client, err := ownClient(sock, "p").SystemRoles(ctx, "p")
		if err != nil {
			t.Fatal(err)
		}
		for role, want := range c.want {
			if got := server.Roles.Value(role); got != want {
				t.Errorf("%s: System %s = %q, want %q", c.name, role, got, want)
			}
			if got := client.Roles.Value(role); got != want {
				t.Errorf("%s: SystemRoles %s = %q, want %q", c.name, role, got, want)
			}
		}
		if server.Roles.Texts["demo"] != c.text || client.Roles.Texts["demo"] != c.text {
			t.Errorf("%s: texts %q / %q", c.name, server.Roles.Texts, client.Roles.Texts)
		}
	}
}
