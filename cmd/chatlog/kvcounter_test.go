// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// chatlog kv inc|dec KEY [N] prints the new value alone; chatlog kv get PATH... prints one path's number alone, several as
// PATH<TAB>N lines (docs/kv-counter.md). Both go through the server, as kv link does.
func TestKVIncDecGetCommands(t *testing.T) {
	dir, st := ownStore(t)
	defer st.Close()
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", map[string]string{"c/w": "word"}, nil); err != nil {
		t.Fatal(err)
	}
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
		err := root.Run(context.Background(), append([]string{"chatlog", "--data-dir", dir, "--socket", sock, "kv", args[0], "--project", "p"}, args[1:]...))
		return out.String(), err
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"inc", "c/s1/a"}, "1\n"},
		{[]string{"inc", "c/s1/a", "5"}, "6\n"},
		{[]string{"dec", "c/s1/a", "2"}, "4\n"},
		{[]string{"dec", "c/s2/a"}, "-1\n"},
		{[]string{"get", "c/s1/a"}, "4\n"},
		{[]string{"get", "c/none"}, "0\n"},
		{[]string{"get", "c/"}, "3\n"},
		{[]string{"get", "c/", "c/s1/", "c/s2/a"}, "c/\t3\nc/s1/\t4\nc/s2/a\t-1\n"},
	} {
		if out, err := run(c.args...); err != nil || out != c.want {
			t.Errorf("%v: %v %q, want %q", c.args, err, out, c.want)
		}
	}
	for _, bad := range [][]string{{"inc", "c/a", "0"}, {"inc", "c/a", "x"}, {"dec", "c/a", "1000000001"}, {"inc"}, {"inc", "c/a", "1", "2"}, {"get"}, {"get", "c/w"}} {
		if out, err := run(bad...); err == nil {
			t.Errorf("%v: accepted: %q", bad, out)
		}
	}
}
