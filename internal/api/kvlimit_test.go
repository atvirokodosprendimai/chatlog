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
	serve := func(name string, h http.HandlerFunc) *Client {
		sock := filepath.Join(testenv.SockDir(t), name)
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		hs := &http.Server{Handler: h}
		go hs.Serve(ln)
		t.Cleanup(func() { hs.Close() })
		return NewClient(sock)
	}
	refuses := serve("refuses.sock", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "refused: rerank and limit rank a walk by a context: give context too", http.StatusBadRequest)
	})
	ignores := serve("ignores.sock", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`[{"key":"a"},{"key":"b"}]`)) })
	walker := serve("walker.sock", func(w http.ResponseWriter, _ *http.Request) {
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
	// a walk or no limit sent to KVReadPage is refused before any request: the walk's reached would be lost in its shape
	for _, r := range []KVReadRequest{walk, {Project: "p", Prefixes: []string{""}}} {
		if _, err := ignores.KVReadPage(ctx, r); err == nil || !strings.Contains(err.Error(), "read it with KVRead") {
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
