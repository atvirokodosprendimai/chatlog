// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// /kv/write inc and dec (docs/kv-counter.md part 1): N a JSON number or a numeric string, 1..1000000000; the answer names
// each counter's new value, and a write without them answers byte for byte as before.
func TestKVWriteIncDecAnswersTheNewValues(t *testing.T) {
	srv, st := server(t)
	if _, err := st.KVWrite(store.WithOwn(context.Background(), "p"), "p", map[string]string{"seed": "x"}, nil); err != nil { // "p" exists first: its creating write warns
		t.Fatal(err)
	}
	if code, body := postOwn(t, srv, "p", "/kv/write", `{"project":"p","inc":{"c/a":2,"c/b":"3"},"dec":{"c/c":1}}`); code != 200 || body != `{"written":3,"counters":{"c/a":2,"c/b":3,"c/c":-1}}`+"\n" {
		t.Fatalf("inc and dec: %d %q", code, body)
	}
	if code, body := post(t, srv, "/kv/write", `{"project":"p","set":{"x":"y"}}`); code != 200 || body != `{"written":1}`+"\n" {
		t.Fatalf("a write without inc/dec answers as before: %d %q", code, body)
	}
	for _, c := range []struct{ name, req, want string }{
		{"0", `"inc":{"k":0}`, "1 to 1000000000"},
		{"over the bound", `"inc":{"k":1000000001}`, "1 to 1000000000"},
		{"negative", `"dec":{"k":-1}`, "1 to 1000000000"},
		{"not whole", `"inc":{"k":1.5}`, "1 to 1000000000"},
		{"a word", `"inc":{"k":"abc"}`, "abc"},
		{"a key in both", `"inc":{"k":1},"dec":{"k":1}`, `"k"`},
		{"counted and set", `"inc":{"k":1},"set":{"k":"5"}`, `"k"`},
	} {
		if code, body := post(t, srv, "/kv/write", `{"project":"p",`+c.req+`}`); code != 400 || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	got, _ := st.KVRead(context.Background(), "p", nil, []string{"c/", "k"}, time.Time{})
	if len(got) != 3 {
		t.Fatalf("a refusal writes nothing: %+v", got)
	}
}

// /kv/read sums (docs/kv-counter.md part 2): opt-in; the plain read becomes {keys, sums}, a page and a walk carry sums
// beside their fields; without it the answer is the plain array as before.
func TestKVReadSumsIsOptInAndCombines(t *testing.T) {
	srv, st := server(t)
	if _, err := st.KVWrite(testCtx, "p", map[string]string{"c/s1/a": "2", "c/s1/b": "3", "c/s2/a": "4", "c/w": "word"}, nil); err != nil {
		t.Fatal(err)
	}
	want := store.KVSumOf{Total: 9, Counters: 3, Skipped: 1, Levels: map[string]int64{"c/": 9, "c/s1/": 5, "c/s2/": 4}}
	_, plain := post(t, srv, "/kv/read", `{"project":"p","prefixes":["c/"]}`)
	if !strings.HasPrefix(plain, "[") || strings.Contains(plain, "sums") {
		t.Fatalf("without sums: the plain array: %s", plain)
	}
	code, body := post(t, srv, "/kv/read", `{"project":"p","prefixes":["c/"],"sums":true,"keys_only":true}`)
	var s KVReadSums
	if err := json.Unmarshal([]byte(body), &s); code != 200 || err != nil || len(s.Keys) != 4 || s.Keys[0].Value != "" || !sumsEqual(s.Sums["c/"], want) {
		t.Fatalf("sums with keys_only: %d %v %s", code, err, body)
	}
	if !strings.Contains(body, `"sums":{"c/":{"total":9,"counters":3,"skipped":1,"levels":{"c/":9,"c/s1/":5,"c/s2/":4}}}`) {
		t.Fatalf("the wire shape: %s", body)
	}
	var page KVReadPage
	if _, body := post(t, srv, "/kv/read", `{"project":"p","prefixes":["c/"],"sums":true,"limit":1}`); json.Unmarshal([]byte(body), &page) != nil || len(page.Keys) != 1 || !sumsEqual(page.Sums["c/"], want) {
		t.Fatalf("sums with limit: %s", body)
	}
	var walk KVReadWalk
	if _, body := post(t, srv, "/kv/read", `{"project":"p","prefixes":["c/"],"sums":true,"follow":2}`); json.Unmarshal([]byte(body), &walk) != nil || len(walk.Keys) != 4 || !sumsEqual(walk.Sums["c/"], want) {
		t.Fatalf("sums with follow: %s", body)
	}
}

func sumsEqual(a, b store.KVSumOf) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// The numbers are judged in internal/api/domain; the shell wraps a refusal into store.ErrRefused and keeps the nil of an
// empty write.
func TestKVDeltasRefusesAsErrRefused(t *testing.T) {
	for _, c := range []struct {
		name     string
		inc, dec map[string]json.Number
		want     map[string]int64
		wantErr  string
	}{
		{name: "empty", want: nil},
		{name: "plain digits", inc: map[string]json.Number{"c/a": "5"}, dec: map[string]json.Number{"c/b": "1000000000"}, want: map[string]int64{"c/a": 5, "c/b": -1000000000}},
		{name: "a sign", inc: map[string]json.Number{"c/a": "+5"}, wantErr: `inc.c/a: N is a whole number from 1 to 1000000000, got "+5"`},
		{name: "both", inc: map[string]json.Number{"k": "1"}, dec: map[string]json.Number{"k": "1"}, wantErr: `key "k" is in both inc and dec: nothing written`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := KVDeltas(c.inc, c.dec)
			if (err == nil) != (c.wantErr == "") || err != nil && (!errors.Is(err, store.ErrRefused) || !strings.HasSuffix(err.Error(), ": "+c.wantErr)) {
				t.Fatalf("error %v, want a refusal ending %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}
