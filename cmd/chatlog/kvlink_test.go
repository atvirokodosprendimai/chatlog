// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// chatlog kv link writes one edge through the server with by or without it, deletes it with --del, and refuses a by
// outside m, me, src before any call.
func TestKVLinkCommandCarriesBy(t *testing.T) {
	dir, st := ownStore(t)
	defer st.Close()
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", map[string]string{"rule/a": "A", "rule/b": "B"}, nil); err != nil {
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
		err := root.Run(context.Background(), append([]string{"chatlog", "--data-dir", dir, "--socket", sock, "kv", "link", "--project", "p"}, args...))
		return out.String(), err
	}
	if out, err := run("--by", "owner", "rule/a", "decided_by", "chat:5"); err != nil || strings.TrimSpace(out) != `{"added":1,"deleted":0,"stated":1}` {
		t.Fatalf("by owner: %v %s", err, out)
	}
	if out, err := run("rule/a", "see_also", "rule/b"); err != nil || !strings.Contains(out, `"added":1`) {
		t.Fatalf("no by: %v %s", err, out)
	}
	if _, err := run("--by", "OWNER", "rule/b", "see_also", "rule/a"); err == nil || !strings.Contains(err.Error(), `by "OWNER" is not one of owner, me, src`) {
		t.Fatalf("by OWNER: %v", err)
	}
	if _, err := run("rule/b", "see_also"); err == nil {
		t.Fatal("two arguments")
	}
	out, _, err := st.KVEdges(context.Background(), "p", []string{"rule/a", "rule/b"}, time.Time{})
	if err != nil || !slices.Equal(out["rule/a"], []store.Edge{{P: "decided_by", O: "chat:5", By: "owner"}, {P: "see_also", O: "rule/b"}}) || len(out["rule/b"]) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	if out, err := run("--del", "rule/a", "decided_by", "chat:5"); err != nil || !strings.Contains(out, `"deleted":1`) {
		t.Fatalf("--del: %v %s", err, out)
	}
	if out, _, _ := st.KVEdges(context.Background(), "p", []string{"rule/a"}, time.Time{}); len(out["rule/a"]) != 1 {
		t.Fatalf("after --del: %+v", out)
	}
}

// `chatlog instructions` is hand text: it must name every link kind of store.KVPredicateTable and every inverse, and say
// how to link (few and exact); `chatlog kv link --help` takes each kind's meaning from the table itself.
func TestEveryPredicateIsNamedInTheInstructionsAndTheCommand(t *testing.T) {
	instructions := instructionsText(instructionsIn{}).Text // the general default
	desc := kvLinkCmd().Description
	for _, p := range store.KVPredicateTable {
		if !strings.Contains(instructions, p.Name) || !strings.Contains(instructions, p.Inverse) {
			t.Errorf("instructions do not name %s or its inverse %s", p.Name, p.Inverse)
		}
		if !strings.Contains(desc, p.Name+" ("+p.Meaning+")") {
			t.Errorf("kv link --help lacks %s with its meaning: %q", p.Name, desc)
		}
	}
	for _, w := range []string{"Link few and exact", "problem_of + solved_by", "decided_by + applies_to", "2-3 links per note"} {
		if !strings.Contains(instructions, w) || !strings.Contains(desc, w) {
			t.Errorf("instructions or kv link --help lost %q", w)
		}
	}
}
