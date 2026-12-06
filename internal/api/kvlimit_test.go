// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// limit without a context caps the plain read: the first N keys in key order, and the answer says it cut and how many
// there were, so nothing is lost silently. A limit the answer fits in cuts nothing; no limit is the plain array as before.
func TestKVReadLimitWithoutContextCapsThePlainRead(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st) // live: fact/a..fact/e (fact/x is deleted)
	code, body := post(t, srv, "/kv/read", `{"project":"p","prefixes":["fact/"],"keys_only":true,"limit":2}`)
	var page KVReadPage
	if err := json.Unmarshal([]byte(body), &page); code != 200 || err != nil || len(page.Keys) != 2 || page.Keys[0].Key != "fact/a" ||
		page.Keys[1].Key != "fact/b" || !page.Truncated || page.Total != 5 {
		t.Fatalf("limit 2: %d %v %s", code, err, body)
	}
	code, body = post(t, srv, "/kv/read", `{"project":"p","prefixes":["fact/"],"limit":5}`)
	page = KVReadPage{}
	if err := json.Unmarshal([]byte(body), &page); code != 200 || err != nil || len(page.Keys) != 5 || page.Truncated || page.Total != 5 ||
		strings.Contains(body, `"truncated"`) {
		t.Fatalf("limit 5 of 5 cuts nothing: %d %v %s", code, err, body)
	}
	code, body = post(t, srv, "/kv/read", `{"project":"p","prefixes":["fact/"]}`)
	var plain []store.KV
	if err := json.Unmarshal([]byte(body), &plain); code != 200 || err != nil || len(plain) != 5 {
		t.Fatalf("no limit is the plain array: %d %v %s", code, err, body)
	}
	if code, body = post(t, srv, "/kv/read", `{"project":"p","prefixes":["fact/"],"limit":-1}`); code != 400 || !strings.Contains(body, "limit is 1 or more") {
		t.Fatalf("limit -1: %d %s", code, body)
	}
}

// a walk with a limit and no context cuts what it reached, in the walk's order, and says the count before the cut; the
// named keys are never cut (a ranked read cuts only the reached ones too).
func TestKVReadWalkLimitWithoutContextCutsReached(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st)
	_, full := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5}`)
	var all KVReadWalk
	if err := json.Unmarshal([]byte(full), &all); err != nil || len(all.Reached) < 3 {
		t.Fatalf("%v %s", err, full)
	}
	code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5,"limit":2}`)
	var w KVReadWalk
	if err := json.Unmarshal([]byte(body), &w); code != 200 || err != nil || len(w.Keys) != 1 || len(w.Reached) != 2 ||
		w.Reached[0].Key != all.Reached[0].Key || w.Reached[1].Key != all.Reached[1].Key || !w.Truncated || w.Total != len(all.Reached) ||
		w.Cap != 0 || w.RankedBy != "" {
		t.Fatalf("walk limit 2: %d %v %s", code, err, body)
	}
}

// rerank alone has nothing to rank by: refused, in one line that says so.
func TestKVReadRerankWithoutContextIsRefused(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st)
	for _, bad := range []string{`"rerank":true`, `"follow":5,"rerank":true`, `"follow":5,"rerank":true,"limit":3`} {
		if code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],`+bad+`}`); code != 400 ||
			!strings.Contains(body, "rerank orders keys by a context: give context too") {
			t.Fatalf("%s: %d %s", bad, code, body)
		}
	}
}
