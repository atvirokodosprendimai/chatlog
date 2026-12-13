// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

// A uses note whose names all resolve answers as before: no UsesUnknownHeader, no uses_unknown field. A name that
// resolves to nothing is said: in the header of a plain read and in the field of a page.
func TestUsesUnknownOnlyWhenANameResolvesToNothing(t *testing.T) {
	srv, st := server(t)
	ctx := ownCtx("b") // b, a made-up project, is born by its first write as its caller's own
	keyA := "aaaa111" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, keyA, "A"); err != nil {
		t.Fatal(err)
	}
	st.KVWrite(ctx, "A", map[string]string{"rule/a": "of A"}, nil)
	read := func(body string) (http.Header, string) {
		t.Helper()
		resp, err := http.Post(srv.URL+"/kv/read", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(resp.Body)
		return resp.Header, b.String()
	}
	plain, page := `{"project":"b","prefixes":["rule/"],"uses":true}`, `{"project":"b","prefixes":["rule/"],"uses":true,"limit":5}`
	st.KVWrite(ctx, "b", map[string]string{"uses": "A"}, nil)
	if h, _ := read(plain); h.Get(UsesHeader) != `["A"]` || h.Get(UsesUnknownHeader) != "" {
		t.Fatalf("all names resolve: %v", h)
	}
	if _, body := read(page); strings.Contains(body, "uses_unknown") {
		t.Fatalf("all names resolve, the page: %s", body)
	}
	st.KVWrite(ctx, "b", map[string]string{"uses": "A billng"}, nil)
	if h, _ := read(plain); h.Get(UsesHeader) != `["A"]` || h.Get(UsesUnknownHeader) != `["billng"]` {
		t.Fatalf("billng: %v", h)
	}
	if _, body := read(page); !strings.Contains(body, `"uses_unknown":["billng"]`) {
		t.Fatalf("billng, the page: %s", body)
	}
}
