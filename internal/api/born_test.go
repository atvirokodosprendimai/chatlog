// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// GET /session/born answers the source of the session's earliest SessionStart row, "" for a session with none.
func TestBornRouteAnswersHowASessionBegan(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, e := range []store.Event{{Event: "SessionStart", Session: "s1", Input: "clear"}, {Event: "SessionStart", Session: "s1", Input: "startup"}} {
		if _, err := st.AddEvent(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	h := Serve(ServeIn{Svc: &search.Service{Store: st}})
	for session, want := range map[string]string{"s1": "clear", "s2": ""} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, BornPath+"?session="+url.QueryEscape(session), nil))
		var out BornOut
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Source != want {
			t.Errorf("%s: %d %s, want source %q", session, w.Code, w.Body, want)
		}
	}
}
