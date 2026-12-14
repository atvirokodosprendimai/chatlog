// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/api/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The store is not pure, so the domain never sees it: these funcs map the store's words and the request's fields into
// its In values, and its refusals back into store.ErrRefused.

// refusal is a domain Refusal as the error the socket answers 400 with; nil when the text is empty.
func refusal(text string) error {
	if text == "" {
		return nil
	}
	return fmt.Errorf("%w: %s", store.ErrRefused, text)
}

// shapeIn is the fields of a kv_read request that pick its answer.
func shapeIn(r KVReadRequest) domain.ShapeIn {
	return domain.ShapeIn{Follow: r.Follow, Limit: r.Limit, Sums: r.Sums}
}

// pageLen is the length a get asked for, bounded by GetDefault.
func pageLen(asked string) int {
	return domain.PageLen(domain.PageLenIn{Asked: asked, Default: GetDefault}).N
}

// cutAt keeps the first limit items when there are more and says it cut.
func cutAt[T any](xs []T, limit int) ([]T, bool) {
	out := domain.CutAt(domain.CutAtIn[T]{Xs: xs, Limit: limit})
	return out.Xs, out.Cut
}

// ownShaped reports whether a header value could be a project name (at most store.OProjectMax bytes).
func ownShaped(own string) bool {
	return domain.OwnShaped(domain.OwnIn{Own: own, Max: store.OProjectMax}).Shaped
}

// readsUses says whether a read asked for uses and names anything a uses project can hold.
func readsUses(req KVReadRequest) bool {
	return domain.ReadsUses(domain.ReadsUsesIn{Uses: req.Uses, LinkedTo: req.LinkedTo,
		Names: append(append([]string{}, req.Keys...), req.Prefixes...), GlobalPrefix: store.GlobalPrefix}).Reads
}

// usesFrom reads a JSON array header of an answer (UsesHeader, UsesUnknownHeader); absent is none.
func usesFrom(h http.Header, name string) ([]string, error) {
	out, err := domain.ParseUses(domain.ParseUsesIn{Name: name, Value: h.Get(name)})
	return out.List, err
}

// looksLikeGuard says whether an unknown field of /kv/write could be a condition in another spelling.
func looksLikeGuard(f string) bool { return domain.LooksLikeGuard(domain.GuardIn{Field: f}).Guard }

// unknownFields names the top-level JSON fields of body that v's struct has no tag for.
func unknownFields(body []byte, v any) []string {
	return domain.UnknownFields(domain.UnknownIn{Body: body, Known: knownFields(v)}).Fields
}

// knownFields is the JSON names v's struct tags (encoding/json reads names without regard to case).
func knownFields(v any) []string {
	t := reflect.TypeOf(v)
	known := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		known = append(known, strings.Split(t.Field(i).Tag.Get("json"), ",")[0])
	}
	return known
}

// checkRead is the refusal of a request whose parameters do not agree, nil when they do.
func checkRead(req KVReadRequest) error {
	return refusal(domain.CheckRead(domain.CheckReadIn{Follow: req.Follow, Limit: req.Limit, Stale: req.Stale,
		Context: req.Context, Rerank: req.Rerank, LinkedTo: req.LinkedTo, LinkedToProject: req.LinkedToProject,
		MaxFollow: store.KVWalkMaxDepth, RecommendedFollow: FollowRecommended, RankLimit: search.KVRankLimit}).Refusal)
}
