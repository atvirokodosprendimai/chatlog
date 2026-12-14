// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package knowpush

import (
	"slices"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// The roles, the store's edges and notes are not pure, so the domain never sees them: these funcs map them into its In
// values.

// setupOf is the shelves the roles name.
func setupOf(r system.Roles) domain.Setup {
	return domain.Setup{Knowledge: r.List("knowledge"), Solved: r.List("knowledge_solved"), Tools: r.Prefix("tools"), Scope: r.Prefix("scope")}
}

// solved says the edge is a solved_by (or its older name fixed_by).
func solved(e store.Edge) bool { return store.KVRelation(e.P) == store.KVSolvedBy }

// factsOf is what a note's edges out and in say.
func factsOf(r system.Roles, out, in []store.Edge) domain.Facts {
	return domain.Facts{Solves: slices.ContainsFunc(out, solved), Solution: slices.ContainsFunc(in, solved), ScopeNodes: wake.ScopeNodes(out, r)}
}

func classifyIn(r system.Roles, n Note) domain.ClassifyIn {
	return domain.ClassifyIn{Setup: setupOf(r), Note: domain.Note{Key: n.Key, Global: n.Global, Head: n.Head, Facts: factsOf(r, n.Out, n.In)}}
}

func linkCandidatesIn(r system.Roles, links []NewLink) domain.LinkCandidatesIn {
	in := domain.LinkCandidatesIn{Solved: r.List("knowledge_solved"), GlobalPrefix: store.GlobalPrefix}
	for _, l := range links {
		in.Links = append(in.Links, domain.Link{Global: l.Global, Solved: store.KVRelation(l.P) == store.KVSolvedBy, S: l.S, O: l.O, OProject: l.OProject})
	}
	return in
}

// collectIn maps what Collect read: the global notes' heads, and for each key the edges out of it and those into it
// (as the key is stored and with the global prefix: an edge's object is stored as written).
func collectIn(r system.Roles, keys []string, out, in map[string][]store.Edge, kvs []store.KV) domain.CollectIn {
	c := domain.CollectIn{Setup: setupOf(r), GlobalPrefix: store.GlobalPrefix, Keys: keys, Facts: make(map[string]domain.Facts, len(keys))}
	for _, kv := range kvs {
		if kv.Project == store.GlobalProject {
			c.Heads = append(c.Heads, domain.Head{Key: kv.Key, Value: kv.Value})
		}
	}
	for _, k := range keys {
		c.Facts[k] = factsOf(r, out[k], append(slices.Clone(in[k]), in[store.GlobalPrefix+k]...))
	}
	return c
}
