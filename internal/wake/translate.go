// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// The translator between the wake's siblings (store, know, system) and the pure domain: it maps their structs to the
// domain's In values, and picks the notes back by the indexes the domain returns.

// domainEdges maps the store's edges to the domain's.
func domainEdges(es []store.Edge) []domain.Edge {
	var out []domain.Edge
	for _, e := range es {
		out = append(out, domain.Edge{S: e.S, P: e.P, O: e.O})
	}
	return out
}

// domainEdgeMap maps each note's edges.
func domainEdgeMap(m map[string][]store.Edge) map[string][]domain.Edge {
	out := make(map[string][]domain.Edge, len(m))
	for k, es := range m {
		out[k] = domainEdges(es)
	}
	return out
}

// freshIn is the freshness filter's input: the notes read, their edges out and into them, the filter and the wake's time.
func freshIn(notes []store.KV, out, into map[string][]store.Edge, f Filter, now time.Time) domain.KeepFreshIn {
	in := domain.KeepFreshIn{Out: domainEdgeMap(out), Into: domainEdgeMap(into), Filter: f, Now: now, GlobalPrefix: store.GlobalPrefix}
	for _, n := range notes {
		in.Notes = append(in.Notes, domain.Note{Key: n.Key, Time: n.Time})
	}
	return in
}

// scopeSkipIn is the scope filter's input: the notes read, their edges out, the follow prefixes and the scope words.
func scopeSkipIn(notes []store.KV, out map[string][]store.Edge, follows []string, roles system.Roles) domain.ScopeSkipIn {
	in := domain.ScopeSkipIn{Out: domainEdgeMap(out), Follows: follows, Scope: roles.Prefix("scope"), EdgeWord: roles.Word("scope_edge"), GlobalPrefix: store.GlobalPrefix}
	for _, n := range notes {
		in.Notes = append(in.Notes, domain.ScopeNote{Key: n.Key, Global: n.Project == store.GlobalProject})
	}
	return in
}

// armOf maps an owed situation to the domain's, with the key that finishes it spelled under the situations role.
func armOf(roles system.Roles, a know.Arm) domain.Arm {
	return domain.Arm{Source: a.Source, Since: a.Since, DoneKey: doneKey(roles, a.Group, a.Session)}
}

// doneKey is the key that finishes a situation's owed wake for a session (an id or its segment): <situations><g>/done/<S>,
// or <situations><g>/done for a session with no segment.
func doneKey(roles system.Roles, group, session string) string {
	return know.Shelves{Roles: roles}.DoneKey(group, session)
}

// pick is the items at the indexes, in order; nil when there are none.
func pick[T any](xs []T, idx []int) []T {
	var out []T
	for _, i := range idx {
		out = append(out, xs[i])
	}
	return out
}

// headOf is a note as the recent pick sees it: named as kv_read finds it (recentName), its project, its last change.
func headOf(k store.KV) domain.Head {
	return domain.Head{Key: recentName(k), Project: k.Project, Changed: k.Changed()}
}

// headsOf is headOf of each note.
func headsOf(ks []store.KV) []domain.Head {
	hs := make([]domain.Head, len(ks))
	for i, k := range ks {
		hs[i] = headOf(k)
	}
	return hs
}
