// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"fmt"

	"github.com/atvirokodosprendimai/chatlog/internal/search/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// A vector search takes its candidates from SQLite's chunks table when it covers the kind asked (fromChunks), else from
// the chromem index as before (candidates_words.md: the words, the promise, the code line by line).

// allVectors asks for every vector there is.
const allVectors = domain.AllVectors

// nearestIn asks for the k vectors of kind nearest q: from chunks when it covers that kind, else idx asked for fallback.
type nearestIn struct {
	kind        string
	idx         *vector.Index
	q           []float32
	k, fallback int
}

// fromChunks says whether a search of kind, with a query of dim floats, reads chunks: when chunks covers the kind. Chunks
// hold only vectors of vector.Dim floats (putChunks writes no other), so a query of another length (an embedder answering
// with another model) never reads them: with idx open chromem answers, with none open the search is refused, naming the
// length, never an empty success. With no chromem index open, any chunk of kind of dim floats covers it (chunks is the
// only index there is). With idx open, chunks covers it only when every vector chatlog recorded (kv_vec, an embedded
// exchange) has a chunk of dim floats and those chunks are at least as many as idx's vectors: a chunks table filled in
// part, with rows of no note, or of another model's length, leaves chromem the source, so no note with only a chromem
// vector is lost. Decided once per search.
func (s *Service) fromChunks(ctx context.Context, kind string, idx *vector.Index, dim int) (bool, error) {
	if s.Store == nil || dim <= 0 {
		return false, nil
	}
	if dim != vector.Dim {
		if idx == nil {
			return false, fmt.Errorf("a query vector of %d floats: chatlog keeps %d (bge-m3) and no chromem index is open", dim, vector.Dim)
		}
		return false, nil
	}
	c, err := s.Store.ChunksCover(ctx, store.ChunksCoverIn{Kind: kind, Dim: dim})
	if err != nil {
		return false, err
	}
	if c.N == 0 {
		return false, nil
	}
	return idx == nil || (!c.Missing && c.N >= idx.Count()), nil
}

// nearest decides the source and asks it once: a search that asks one page (vectorList).
func (s *Service) nearest(ctx context.Context, in nearestIn) ([]vector.Hit, bool, error) {
	chunks, err := s.fromChunks(ctx, in.kind, in.idx, len(in.q))
	if err != nil {
		return nil, false, err
	}
	return s.nearestFrom(ctx, in, chunks)
}

// nearestFrom returns the candidates best first from chunks (chunks true) or idx, and all: whether they are every vector
// there was to ask.
func (s *Service) nearestFrom(ctx context.Context, in nearestIn, chunks bool) ([]vector.Hit, bool, error) {
	if chunks {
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
	if in.idx == nil {
		return nil, false, fmt.Errorf("no vectors yet: chunks holds none of kind %s and the vector index is not open (the server writes vectors as it embeds; run chatlog doctor)", in.kind)
	}
	hits, err := in.idx.Query(ctx, in.q, in.fallback)
	if err != nil {
		return nil, false, err
	}
	return hits, in.fallback >= in.idx.Count(), nil
}

// kvChunks says whether the kv searches, with queries of dim floats, read chunks (fromChunks over KVVec).
func (s *Service) kvChunks(ctx context.Context, dim int) (bool, error) {
	return s.fromChunks(ctx, store.ChunkKV, s.KVVec, dim)
}

// kvAnyVectors says whether a kv search can have vectors at all before it embeds: KVVec open, or a kv chunk of any
// length (the exact choice, kvChunks, needs the query's length).
func (s *Service) kvAnyVectors(ctx context.Context) (bool, error) {
	if s.KVVec != nil {
		return true, nil
	}
	if s.Store == nil {
		return false, nil
	}
	return s.Store.HasChunks(ctx, store.ChunkKV)
}

// kvCandidates is the k kv vectors nearest q from chunks (chunks: the search's kvChunks), else every vector of KVVec,
// as before.
func (s *Service) kvCandidates(ctx context.Context, q []float32, k int, chunks bool) ([]vector.Hit, bool, error) {
	return s.nearestFrom(ctx, nearestIn{kind: store.ChunkKV, idx: s.KVVec, q: q, k: k, fallback: allVectors}, chunks)
}

// kvFirstPage is how many candidates kv_search reads live first; every vector when limit x 50 would pass the largest
// int (the sizes are the pure T in internal/search/domain).
func kvFirstPage(limit int) int { return domain.FirstPage(domain.FirstPageIn{Limit: limit}).N }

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
	chunks, err := s.kvChunks(ctx, len(in.q)) // once: every page reads the same source
	if err != nil {
		return nil, err
	}
	return s.kvSearchFrom(ctx, in, chunks)
}

// kvSearchFrom is kvSearch from the source chunks names (kvChunks), decided by the caller: the phrasings of one search
// read one source.
func (s *Service) kvSearchFrom(ctx context.Context, in kvSearchIn, chunks bool) ([]KVHit, error) {
	return s.kvPages(ctx, in, func(k int) ([]vector.Hit, bool, error) { return s.kvCandidates(ctx, in.q, k, chunks) })
}

// kvAsk asks for the k nearest candidates, best first, and all: whether they are every vector there was.
type kvAsk func(k int) ([]vector.Hit, bool, error)

// kvPages is kvSearch's page loop over ask; a page <= 0 is the least page. Which page to ask, which hits are new, which
// notes are taken and when the loop ends are the pure T in internal/search/domain; this reads the live notes between.
func (s *Service) kvPages(ctx context.Context, in kvSearchIn, ask kvAsk) ([]KVHit, error) {
	var (
		t    domain.TakeState
		seen map[int64]bool
		pool []KVHit // the live notes read so far; the domain cites each by its place here
	)
	for turn := 1; ; turn++ {
		cands, all, err := ask(domain.AskSize(domain.AskSizeIn{Turn: turn, Page: in.page}).K)
		if err != nil {
			return nil, err
		}
		fresh := domain.Unseen(unseenIn(cands, seen))
		seen = fresh.Seen
		if len(fresh.Hits) > 0 {
			rids := make([]int64, len(fresh.Hits))
			for i, h := range fresh.Hits {
				rids[i] = h.ID
			}
			live, err := s.Store.KVLatestWith(ctx, in.project, rids, in.prefix, in.withDeleted)
			if err != nil {
				return nil, err
			}
			var page []domain.Cand
			page, pool = candsOf(fresh.Hits, live, pool)
			t = domain.Take(domain.TakeIn{State: t, Page: page, Limit: in.limit}).State
		}
		if domain.Done(domain.DoneIn{Own: len(t.Own), Limit: in.limit, All: all, Page: len(fresh.Hits)}).Done {
			return hitsAt(pool, domain.Answer(domain.AnswerIn{State: t, Limit: in.limit}).Refs), nil
		}
	}
}
