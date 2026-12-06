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

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// the client sends a limit without a context to KVReadPage; against a server from before it (one that refuses it, and one
// that ignores it and answers the plain array) the error says to restart the server; a walk that answers more reached
// keys than the limit asked is such a server too.
func TestClientSendsALimitToKVReadPage(t *testing.T) {
	ctx := context.Background()
	if _, err := NewClient(filepath.Join(testenv.SockDir(t), "none.sock")).KVRead(ctx, KVReadRequest{Project: "p", Prefixes: []string{""}, Limit: 3}); err == nil || !strings.Contains(err.Error(), "KVReadPage") {
		t.Fatalf("KVRead limit 3: %v", err)
	}
	dir := testenv.SockDir(t)
	serve := func(sock string, h http.HandlerFunc) *Client {
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		hs := &http.Server{Handler: h}
		go hs.Serve(ln)
		t.Cleanup(func() { hs.Close() })
		return NewClient(sock)
	}
	refuses := serve(filepath.Join(dir, "refuses.sock"), func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "refused: rerank and limit rank a walk by a context: give context too", http.StatusBadRequest)
	})
	ignores := serve(filepath.Join(dir, "ignores.sock"), func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`[{"key":"a"},{"key":"b"}]`)) })
	walker := serve(filepath.Join(dir, "walker.sock"), func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"keys":[],"reached":[{"key":"a"},{"key":"b"}]}`))
	})
	page := KVReadRequest{Project: "p", Prefixes: []string{""}, Limit: 1}
	walk := KVReadRequest{Project: "p", Keys: []string{"a"}, Follow: 5, Limit: 1}
	for name, err := range map[string]error{
		"page, refused": func() error { _, err := refuses.KVReadPage(ctx, page); return err }(),
		"page, ignored": func() error { _, err := ignores.KVReadPage(ctx, page); return err }(),
		"walk, refused": func() error { _, err := refuses.KVReadWalk(ctx, walk); return err }(),
		"walk, ignored": func() error { _, err := walker.KVReadWalk(ctx, walk); return err }(),
	} {
		if err == nil || !strings.Contains(err.Error(), "restart it with the new binary") {
			t.Fatalf("%s: %v", name, err)
		}
	}
	walk.Limit = 2 // the walker's answer fits: no error
	if _, err := walker.KVReadWalk(ctx, walk); err != nil {
		t.Fatalf("a walk within the limit: %v", err)
	}
	// a new server's page decodes whole
	pager := serve(filepath.Join(dir, "pager.sock"), func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"keys":[{"key":"a"}],"truncated":true,"total":2}`))
	})
	if got, err := pager.KVReadPage(ctx, page); err != nil || len(got.Keys) != 1 || got.Keys[0].Key != "a" || !got.Truncated || got.Total != 2 {
		t.Fatalf("a page: %+v %v", got, err)
	}
	// a walk or no limit sent to KVReadPage is refused before any request (the walk's reached would be lost in its shape),
	// each naming the method that reads it
	for want, r := range map[string]KVReadRequest{"read it with KVReadWalk": walk, "the plain array: read it with KVRead": {Project: "p", Prefixes: []string{""}}} {
		if _, err := pager.KVReadPage(ctx, r); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("KVReadPage %+v: %v", r, err)
		}
	}
}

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
	// a plain read has one list, so named keys are cut too (a walk never cuts them); with follow 1 each kept key has its edges
	code, body = post(t, srv, "/kv/read", `{"project":"p","keys":["fact/c","fact/a","fact/b"],"follow":1,"limit":1}`)
	page = KVReadPage{}
	if err := json.Unmarshal([]byte(body), &page); code != 200 || err != nil || len(page.Keys) != 1 || page.Keys[0].Key != "fact/a" ||
		!page.Truncated || page.Total != 3 || len(page.Keys[0].Out) == 0 {
		t.Fatalf("named keys, follow 1, limit 1: %d %v %s", code, err, body)
	}
}

// a walk with a limit and no context cuts what it reached, in the walk's order, and says the count before the cut; the
// named keys are never cut (a ranked read cuts only the reached ones too).
func TestKVReadWalkLimitWithoutContextCutsReached(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st)
	_, full := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5}`)
	var all KVReadWalk
	if err := json.Unmarshal([]byte(full), &all); err != nil || len(all.Reached) != 4 {
		t.Fatalf("the fixture reaches fact/b..fact/e: %v %s", err, full)
	}
	code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5,"limit":2}`)
	var w KVReadWalk
	if err := json.Unmarshal([]byte(body), &w); code != 200 || err != nil || len(w.Keys) != 1 || len(w.Reached) != 2 ||
		w.Reached[0].Key != all.Reached[0].Key || w.Reached[1].Key != all.Reached[1].Key || !w.Truncated || w.Total != 4 ||
		w.Cap != 0 || w.RankedBy != "" {
		t.Fatalf("walk limit 2: %d %v %s", code, err, body)
	}
	// a limit equal to what the walk reached cuts nothing: all four kept, no truncated, total 4
	code, body = post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5,"limit":4}`)
	w = KVReadWalk{}
	if err := json.Unmarshal([]byte(body), &w); code != 200 || err != nil || len(w.Reached) != 4 || w.Truncated || w.Total != 4 ||
		strings.Contains(body, `"truncated"`) {
		t.Fatalf("walk limit 4 of 4: %d %v %s", code, err, body)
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
