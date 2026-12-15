// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"net/http"
	"net/url"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// BornPath is the route that answers how a session began; an older server has none (404).
const BornPath = "/session/born"

// BornIn names the session whose start is asked.
type BornIn struct {
	Session string
}

// BornOut is the SessionStart source the session began with (startup, resume, clear or compact); "" when its hooks
// recorded none.
type BornOut struct {
	Source string `json:"source"`
}

// Born asks the server how a session began.
func (c *Client) Born(ctx context.Context, in BornIn) (BornOut, error) {
	var out BornOut
	return out, c.do(ctx, http.MethodGet, BornPath+"?"+url.Values{"session": {in.Session}}.Encode(), nil, &out)
}

// bornRoute answers BornPath from the store's event rows; the store is read per request (a Serve with no service builds
// its routes all the same).
func bornRoute(svc *search.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.Store.SessionBorn(r.Context(), store.SessionBornIn{Session: r.URL.Query().Get("session")})
		reply(w, BornOut{Source: out.Source}, err)
	}
}
