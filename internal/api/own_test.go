// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// TestOwnMarkedTakesOnlyANameShapedHeader: the header's word is the request's own (an unknown word resolves to itself,
// with no error) only when a project name could be it: at most store.OProjectMax bytes, valid UTF-8, no control or format
// character; else the request has no own and the word is refused as unknown.
func TestOwnMarkedTakesOnlyANameShapedHeader(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, tc := range []struct {
		own  string
		ours bool
	}{
		{"agent-x", true},
		{strings.Repeat("x", store.OProjectMax), true},
		{strings.Repeat("x", store.OProjectMax+1), false},
		{"agent\x01x", false},
		{"agent\tx", false},
		{"agent\xffx", false}, // not valid UTF-8
		{"agent​x", false},    // zero-width space, a format character
		{"agent‮x", false},    // right-to-left override, a format character
		{"agent-éx", true},    // a letter outside ASCII is a name's
	} {
		var key string
		var got error
		h := ownMarked(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			key, got = st.ResolveProject(r.Context(), tc.own)
		}))
		req := httptest.NewRequest("POST", "http://chatlog/kv/read", nil)
		req.Header[OwnProjectHeader] = []string{tc.own} // set raw: a client could send what Header.Set would not check
		h.ServeHTTP(httptest.NewRecorder(), req)
		if tc.ours {
			if got != nil || key != tc.own {
				t.Errorf("own %q (%d bytes): want it resolved as itself, got %q %v", tc.own, len(tc.own), key, got)
			}
		} else if !errors.Is(got, store.ErrUnknownProject) {
			t.Errorf("own %q (%d bytes): want it refused as unknown, got %q %v", tc.own, len(tc.own), key, got)
		}
	}
}

// TestClientMarksOwnOnEveryRequest: a client with Own sends it as OwnProjectHeader; one without sends no header.
func TestClientMarksOwnOnEveryRequest(t *testing.T) {
	for _, tc := range []struct{ own, want string }{
		{"abc1234" + "000000000000000000000000000000000", "abc1234" + "000000000000000000000000000000000"},
		{"agent-x", "agent-x"},
		{"", ""},
	} {
		req := httptest.NewRequest("POST", "http://chatlog/kv/read", nil)
		(&Client{Own: tc.own}).markOwn(req)
		if got := req.Header.Get(OwnProjectHeader); got != tc.want {
			t.Errorf("Own %q: header %q, want %q", tc.own, got, tc.want)
		}
		if _, set := req.Header[OwnProjectHeader]; set != (tc.want != "") {
			t.Errorf("Own %q: header set %v", tc.own, set)
		}
	}
}
