// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// Through the client, as channel.go's wake/ read, the hook's recall and the act gate's recall ask: KVRead and KVSearch
// with Uses unset return none of a used project's rows, and the *WithUses calls keep Uses as the caller set it.
func TestClientReadAndSearchReachUsedProjectsOnlyWhenTheCallerAsks(t *testing.T) {
	st, _ := usesServer(t)
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	c, ctx := NewClient(sock), context.Background()
	if kv, err := c.KVRead(ctx, KVReadRequest{Project: "b", Prefixes: []string{"wake/"}}); err != nil || len(kv) != 0 {
		t.Fatalf("client KVRead of wake/, uses unset: %+v %v", kv, err)
	}
	if out, err := c.KVReadWithUses(ctx, KVReadRequest{Project: "b", Prefixes: []string{"wake/"}}); err != nil || len(out.Keys) != 0 || out.Uses != nil {
		t.Fatalf("KVReadWithUses, uses unset: %+v %v", out, err)
	}
	if hits, err := c.KVSearch(ctx, KVSearchRequest{Project: "b", Query: "rule", Mode: KVModeFTS}); err != nil || len(hits) != 2 ||
		hits[0].Project != "b" || hits[1].Project != "b" {
		t.Fatalf("client KVSearch, uses unset: %+v %v", hits, err)
	}
	out, err := c.KVReadWithUses(ctx, KVReadRequest{Project: "b", Prefixes: []string{"wake/"}, Uses: true})
	if err != nil || len(out.Keys) != 1 || len(out.Uses) != 1 {
		t.Fatalf("KVReadWithUses, uses set: %+v %v", out, err)
	}
}

// usesServer: project b uses A; A holds wake/x and rule/a; b holds its own rule/a, which rule/new supersedes.
func usesServer(t *testing.T) (*store.Store, func(body string) (int, string)) {
	t.Helper()
	srv, st := server(t)
	ctx := ownCtx("b") // b, a made-up project, is born by its first write as its caller's own
	keyA := "aaaa111" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, keyA, "A"); err != nil {
		t.Fatal(err)
	}
	for p, set := range map[string]map[string]string{
		"A": {"wake/x": "A's follow line", "rule/a": "A's rule"},
		"b": {store.UsesKey: "A", "rule/a": "b's rule", "rule/new": "b's newer rule"},
	} {
		if _, err := st.KVWrite(ctx, p, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.KVLink(ctx, "b", []store.Link{{S: "rule/new", P: store.KVSupersedes, O: "rule/a"}}, nil); err != nil {
		t.Fatal(err)
	}
	return st, func(body string) (int, string) { return post(t, srv, "/kv/read", body) }
}

// A client that does not ask for uses (channel.go's wake/ read, any KVRead) gets no used project's rows; one that asks does.
func TestKVReadReadsUsedProjectsOnlyWhenAsked(t *testing.T) {
	_, read := usesServer(t)
	if code, body := read(`{"project":"b","prefixes":["wake/"]}`); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("not asked: %d %s", code, body)
	}
	if code, body := read(`{"project":"b","prefixes":["wake/"],"uses":true}`); code != 200 || !strings.Contains(body, "A's follow line") {
		t.Fatalf("asked: %d %s", code, body)
	}
}

// Edges and superseded marks are keyed by key name in the reading project: a used project's row of the same name gets
// neither, and a walk starts from the project's own rows.
func TestKVReadEdgesAndSupersededMarkOnlyTheProjectsOwnRows(t *testing.T) {
	_, read := usesServer(t)
	code, body := read(`{"project":"b","keys":["rule/a"],"follow":1,"uses":true}`)
	var kv []store.KV
	if err := json.Unmarshal([]byte(body), &kv); code != 200 || err != nil || len(kv) != 2 {
		t.Fatalf("follow 1: %d %v %s", code, err, body)
	}
	for _, e := range kv {
		if mine := e.Project == "b"; mine != (len(e.In) == 1) {
			t.Fatalf("follow 1: only b's rule/a has b's in-edge: %s", body)
		}
	}
	code, body = read(`{"project":"b","keys":["rule/a"],"follow":2,"uses":true}`)
	var walk KVReadWalk
	if err := json.Unmarshal([]byte(body), &walk); code != 200 || err != nil || len(walk.Keys) != 2 {
		t.Fatalf("follow 2: %d %v %s", code, err, body)
	}
	for _, e := range walk.Keys {
		if mine := e.Project == "b"; mine != (len(e.SupersededBy) == 1) {
			t.Fatalf("follow 2: only b's rule/a is superseded: %s", body)
		}
	}
}
