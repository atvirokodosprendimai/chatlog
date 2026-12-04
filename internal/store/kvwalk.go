// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
	"time"
)

// A walk is recall over the edges: from the keys a read named it goes out level by level along kv_link, both ways, and
// returns every key it meets with its head, so one call shows the neighbourhood of a question and the reader opens the best
// few whole. Depth 1 is the named keys themselves (a follow 1 read: their edges); a key at depth d is d-1 hops from one.

const (
	// KVWalkMaxDepth is the deepest follow a read takes; KVWalkDepth the one recommended.
	KVWalkMaxDepth = 10
	KVWalkDepth    = 5
	// KVWalkCap bounds the keys one walk returns, so a hub (a key with many edges) cannot flood the answer.
	KVWalkCap = 500
	// kvWalkBatch bounds the keys of one query: a level can be wide (a start of every key), and SQLite bounds the variables.
	kvWalkBatch = 400
)

// Reached is a key a walk met past depth 1: its head (the value, never the body), its shortest depth and the edge that
// first reached it.
type Reached struct {
	Key   string `json:"key"`
	Head  string `json:"head,omitempty"`
	Depth int    `json:"depth"`
	Via   Link   `json:"via"`
}

// KVWalkIn starts a walk. Start is the depth-1 keys (they are never reached again); Depth is the follow, 2..KVWalkMaxDepth;
// Cap is the most keys returned, zero meaning KVWalkCap; At, zero for now, walks the edges and notes as they stood then;
// WithDeleted also walks deleted keys; KeysOnly leaves the heads out.
type KVWalkIn struct {
	Project     string
	Start       []string
	Depth       int
	Cap         int
	At          time.Time
	WithDeleted bool
	KeysOnly    bool
}

// KVWalkOut is what the walk met, in the order it met it: by depth, then by the edges in (s, p, o) order. Truncated says
// the cap stopped it: more keys stood beyond the last one.
type KVWalkOut struct {
	Reached   []Reached
	Truncated bool
}

// KVWalk walks the links breadth first from in.Start to in.Depth. Every key appears once, at its shortest depth; a link's
// far end that is not a key (a pointer: chat:<id>, repo@sha) or is deleted (unless WithDeleted) is neither returned nor
// walked on.
func (s *Store) KVWalk(ctx context.Context, in KVWalkIn) (KVWalkOut, error) {
	out := KVWalkOut{Reached: []Reached{}}
	if in.Depth < 2 {
		return out, nil
	}
	if in.Cap <= 0 {
		in.Cap = KVWalkCap
	}
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, k := range in.Start {
		seen[k] = true
	}
	frontier := slices.Clone(in.Start)
	for depth := 2; depth <= in.Depth && len(frontier) > 0; depth++ {
		// The far ends of the frontier's links, each with the first link that names it, in link order.
		at := map[string]bool{}
		for _, k := range frontier {
			at[k] = true
		}
		var cand []string
		via := map[string]Link{}
		for part := range slices.Chunk(frontier, kvWalkBatch) {
			links, err := s.liveLinks(ctx, project, `s IN (%s) OR o IN (%s)`, part, in.At)
			if err != nil {
				return out, err
			}
			for _, l := range links {
				for _, far := range [2]string{l.O, l.S} {
					near := l.S
					if far == l.S {
						near = l.O
					}
					if !at[near] || seen[far] {
						continue
					}
					if _, ok := via[far]; !ok {
						via[far] = l
						cand = append(cand, far)
					}
				}
			}
		}
		// Only the far ends that are keys go on; a pointer is seen once and dropped.
		heads := map[string]string{}
		for part := range slices.Chunk(cand, kvWalkBatch) {
			kv, err := s.KVReadFull(ctx, project, part, nil, in.At, in.WithDeleted, false)
			if err != nil {
				return out, err
			}
			for _, e := range kv {
				heads[e.Key] = e.Value
			}
		}
		frontier = frontier[:0:0]
		for _, k := range cand {
			seen[k] = true
			head, ok := heads[k]
			if !ok {
				continue
			}
			if len(out.Reached) == in.Cap {
				out.Truncated = true
				return out, nil
			}
			if in.KeysOnly {
				head = ""
			}
			out.Reached = append(out.Reached, Reached{Key: k, Head: head, Depth: depth, Via: via[k]})
			frontier = append(frontier, k)
		}
	}
	return out, nil
}
