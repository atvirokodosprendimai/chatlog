// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"errors"
	"math"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// A vector search takes its candidates from SQLite's chunks table when it holds vectors of the kind asked, else from the
// chromem index as before (candidates_words.md: the words, the promise, the code line by line).

// allVectors asks for every vector there is.
const allVectors = math.MaxInt

const (
	// kvPageMin is the least first page of kv_search: one KVLatestWith batch (500 ids), the unit of its cost.
	kvPageMin = 500
	// kvPagePerHit is how many candidates the first page holds per wanted hit: about one vector in 40 was a live note
	// in a project's scope on the measured store (8 projects x 5 revisions).
	kvPagePerHit = 50
	// kvWiden is how much a page that left the answer short grows: the scans grow with the log of the store's size.
	kvWiden = 4
)

// nearestIn asks for the k vectors of kind nearest q: from chunks when it holds that kind, else idx asked for fallback.
type nearestIn struct {
	kind        string
	idx         *vector.Index
	q           []float32
	k, fallback int
}

// nearest returns the candidates best first, and all: whether they are every vector there was to ask.
func (s *Service) nearest(ctx context.Context, in nearestIn) ([]vector.Hit, bool, error) {
	if s.Store != nil {
		has, err := s.Store.HasChunks(ctx, in.kind)
		if err != nil {
			return nil, false, err
		}
		if has {
			got, err := s.Store.NearChunks(ctx, store.NearChunksIn{Kind: in.kind, Query: in.q, K: in.k})
			if err != nil {
				return nil, false, err
			}
			hits := make([]vector.Hit, len(got))
			for i, h := range got {
				hits[i] = vector.Hit{ID: h.ParentID, Score: h.Score}
			}
			return hits, len(got) < in.k, nil
		}
	}
	if in.idx == nil {
		return nil, false, errors.New("no vector index configured")
	}
	hits, err := in.idx.Query(ctx, in.q, in.fallback)
	if err != nil {
		return nil, false, err
	}
	return hits, in.fallback >= in.idx.Count(), nil
}

// kvCandidates is the k kv vectors nearest q; while chunks holds none, every vector of KVVec, as before.
func (s *Service) kvCandidates(ctx context.Context, q []float32, k int) ([]vector.Hit, bool, error) {
	return s.nearest(ctx, nearestIn{kind: store.ChunkKV, idx: s.KVVec, q: q, k: k, fallback: allVectors})
}

// kvFirstPage is how many candidates kv_search reads live first.
func kvFirstPage(limit int) int { return max(limit*kvPagePerHit, kvPageMin) }

// widen is the next page's size: k x kvWiden, or every vector when that would pass the largest int.
func widen(k int) int {
	if k > allVectors/kvWiden {
		return allVectors
	}
	return k * kvWiden
}

// kvSearchIn is one kv_search after the embed: the notes of project nearest q under prefix.
type kvSearchIn struct {
	project, prefix string
	q               []float32
	limit, page     int
	withDeleted     bool
}

// kvSearch reads live only a prefix of the ranking, widening it until the project's own and global notes fill the
// limit or every vector was seen: the answer the whole ranking gives (candidates_words.md, why the answer is equal).
func (s *Service) kvSearch(ctx context.Context, in kvSearchIn) ([]KVHit, error) {
	var t kvTake
	seen := map[int64]bool{}
	for k := in.page; ; k = widen(k) {
		cands, all, err := s.kvCandidates(ctx, in.q, k)
		if err != nil {
			return nil, err
		}
		var page []vector.Hit
		for _, h := range cands {
			if !seen[h.ID] {
				seen[h.ID] = true
				page = append(page, h)
			}
		}
		if len(page) > 0 {
			rids := make([]int64, len(page))
			for i, h := range page {
				rids[i] = h.ID
			}
			live, err := s.Store.KVLatestWith(ctx, in.project, rids, in.prefix, in.withDeleted)
			if err != nil {
				return nil, err
			}
			t = t.add(page, live, in.limit)
		}
		if len(t.own) >= in.limit || all || len(page) == 0 {
			return t.answer(in.limit), nil
		}
	}
}

// kvTake is what kv_search has taken so far: the project's own and global notes (at most the limit) and a used
// project's (store.KV.Used), each in the ranking's order.
type kvTake struct{ own, used []KVHit }

// add walks one page of the ranking: a live used note goes to used, any other live note to own while own is short of
// limit; a hit with no live note is dropped. Pure.
func (t kvTake) add(page []vector.Hit, live map[int64]store.KV, limit int) kvTake {
	for _, h := range page {
		if e, ok := live[h.ID]; ok && e.Used {
			t.used = append(t.used, KVHit{KV: e, Score: h.Score})
		} else if ok && len(t.own) < limit {
			t.own = append(t.own, KVHit{KV: e, Score: h.Score})
		}
	}
	return t
}

// answer is own, then the used notes that fit in what is left of limit; never nil.
func (t kvTake) answer(limit int) []KVHit {
	out := append([]KVHit{}, t.own...)
	return append(out, t.used[:min(len(t.used), limit-len(t.own))]...)
}
