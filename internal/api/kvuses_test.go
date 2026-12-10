// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// usesServer: project b uses A; A holds wake/x and rule/a; b holds its own rule/a, which rule/new supersedes.
func usesServer(t *testing.T) (*store.Store, func(body string) (int, string)) {
	t.Helper()
	srv, st := server(t)
	ctx := context.Background()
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
