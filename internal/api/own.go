// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// OwnProjectHeader names, on a request to the server, the caller's own default project (its CHATLOG_PROJECT, or its
// directory's key): the one project an unknown word may be born as (store.WithOwn). A project the request NAMES
// otherwise must be one the store knows.
const OwnProjectHeader = "Chatlog-Own-Project"

// sentOwnCtx marks a request whose OwnProjectHeader named an own project ownMarked took.
type sentOwnCtx struct{}

// ownMarked serves h with each request's context marked with the caller's own default project, as its OwnProjectHeader
// names it (store.WithOwn; a request without the header is marked with nothing). A value no project name can be (see
// ownShaped) marks nothing: an oddly shaped word is never born as own.
func ownMarked(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		own := r.Header.Get(OwnProjectHeader)
		if !ownShaped(own) {
			own = ""
		}
		ctx := store.WithOwn(r.Context(), own)
		if strings.TrimSpace(own) != "" {
			ctx = context.WithValue(ctx, sentOwnCtx{}, true)
		}
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ownShaped reports whether a header value could be a project name: at most store.OProjectMax bytes, valid UTF-8, and no
// control or format character (a zero-width space or a direction override makes a word that prints as another).
func ownShaped(own string) bool {
	return len(own) <= store.OProjectMax && utf8.ValidString(own) &&
		!strings.ContainsFunc(own, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

// sentOwn reports whether ctx's request named its own project by OwnProjectHeader (one ownMarked took).
func sentOwn(ctx context.Context) bool {
	v, _ := ctx.Value(sentOwnCtx{}).(bool)
	return v
}

// markOwn sets the OwnProjectHeader of a request this client sends to its Own; an empty Own sends none.
func (c *Client) markOwn(req *http.Request) {
	if c.Own != "" {
		req.Header.Set(OwnProjectHeader, c.Own)
	}
}
