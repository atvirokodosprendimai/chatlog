// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// GET /project with a root answers the key the root cache holds for that root, the key the hooks and the CLI use there;
// a root it does not hold, or no root, answers the name as before. The route only reads the cache.
func TestProjectRouteAnswersTheRootCachesKeyForARoot(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	git, older := strings.Repeat("7", 40), strings.Repeat("0", 40)
	st.PutRootKey("/ws/a", older)
	h := Serve(ServeIn{Svc: &search.Service{Store: st}})
	for name, tc := range map[string]struct{ query, want string }{
		"cached root":     {url.Values{"name": {git}, "root": {"/ws/a"}}.Encode(), older},
		"root not cached": {url.Values{"name": {git}, "root": {"/ws/b"}}.Encode(), git},
		"no root":         {url.Values{"name": {git}}.Encode(), git},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/project?"+tc.query, nil))
		var out ProjectOut
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Key != tc.want {
			t.Errorf("%s: %d %s, want key %s", name, w.Code, w.Body, tc.want)
		}
	}
	if _, ok := st.RootKey("/ws/b"); ok {
		t.Fatal("the route recorded a root it was only asked about")
	}
}
