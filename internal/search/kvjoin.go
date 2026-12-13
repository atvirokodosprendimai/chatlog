// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/atvirokodosprendimai/chatlog/internal/search/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// KVSearchManyIn is one kv search with several phrasings of the same question: each is searched as KVSearch searches
// one, and the hits are joined by note at the best score, then cut to Limit (default 10). FTS searches by words
// (store.KVFind per phrasing) instead of by meaning.
type KVSearchManyIn struct {
	Project     string
	Queries     []string
	Prefix      string
	Limit       int
	WithDeleted bool
	FTS         bool
}

// kvQueries is qs without blank strings and without exact repeats, in their order; more than domain.MaxQueries is
// refused (store.ErrRefused).
func kvQueries(qs []string) ([]string, error) {
	out, err := domain.Queries(domain.QueriesIn{Queries: qs})
	var many *domain.TooManyError
	if errors.As(err, &many) {
		return nil, fmt.Errorf("%w: %s", store.ErrRefused, err)
	}
	return out.Queries, err
}

// joinKVHits joins the answers of several phrasings (kvjoin_words.md): one list is returned as it came (each search
// already cut it to limit, own then used); more are joined by (project, key) at the best score, the own and global
// notes by score (ties by key, then project) cut to limit, then the used projects' notes the same way in what is left.
// Never nil. The order is the pure T's (internal/search/domain); the hits are mapped in and back by place.
func joinKVHits(lists [][]KVHit, limit int) []KVHit {
	in, flat := joinIn(lists, limit)
	return hitsAt(flat, domain.Join(in).Refs)
}

// KVSearchMany is KVSearch, or with FTS a search by words, over several phrasings of one question (KVSearchManyIn). No
// phrasing with text: by meaning the error KVSearch gives an empty query; by words the store's answer to an empty one.
func (s *Service) KVSearchMany(ctx context.Context, in KVSearchManyIn) ([]KVHit, error) {
	qs, err := kvQueries(in.Queries)
	if err != nil {
		return nil, err
	}
	if in.Limit <= 0 {
		in.Limit = 10
	}
	if in.FTS {
		return s.kvFindMany(ctx, in, qs)
	}
	if len(qs) == 0 {
		return nil, errors.New("empty query")
	}
	return s.kvSearchMany(ctx, in, qs)
}

// kvSearchMany is the search by meaning of qs (each with text, at least one): the project resolved before the embedder
// is asked, ONE embed call for every phrasing, the source (chunks or the chromem index) decided once for all of them,
// one paged search per vector (side by side when more than one; the first error cancels the others), joined.
func (s *Service) kvSearchMany(ctx context.Context, in KVSearchManyIn, qs []string) ([]KVHit, error) {
	if _, err := s.Store.ResolveProject(ctx, in.Project); err != nil { // before the embedder is asked: a request that names none is no work
		return nil, err
	}
	ectx, cancel := context.WithTimeout(ctx, queryEmbedWait)
	defer cancel()
	vecs, err := s.TEI.Embed(ectx, qs)
	if err != nil {
		return nil, err
	}
	chunks, err := s.kvChunks(ctx, len(vecs[0])) // one embedder, one length: every phrasing reads the same source
	if err != nil {
		return nil, err
	}
	// the notes of a hundred projects share one index: the ranking is read live a page at a time, what is not this
	// project's is dropped, until the limit is met or every vector was seen (candidates_words.md)
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	one := func(q []float32) ([]KVHit, error) {
		hits, err := s.kvSearchFrom(sctx, kvSearchIn{project: in.Project, prefix: in.Prefix, q: q, limit: in.Limit, page: kvFirstPage(in.Limit), withDeleted: in.WithDeleted}, chunks)
		if err != nil {
			stop() // the answer is an error now: the other phrasings' searches need not finish
		}
		return hits, err
	}
	lists := make([][]KVHit, len(vecs))
	errs := make([]error, len(vecs))
	if len(vecs) == 1 {
		lists[0], errs[0] = one(vecs[0])
	} else {
		var wg sync.WaitGroup
		for i, v := range vecs {
			wg.Go(func() { lists[i], errs[i] = one(v) })
		}
		wg.Wait()
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return joinKVHits(lists, in.Limit), nil
}

// kvFindMany is the search by words of qs, one store.KVFind per phrasing (milliseconds each, so one after another),
// joined; no phrasing: one KVFind of the empty query, as a search by words without queries answers it.
func (s *Service) kvFindMany(ctx context.Context, in KVSearchManyIn, qs []string) ([]KVHit, error) {
	if len(qs) == 0 {
		qs = []string{""}
	}
	lists := make([][]KVHit, len(qs))
	for i, q := range qs {
		found, err := s.Store.KVFind(ctx, store.KVFindIn{Project: in.Project, Query: q, Prefix: in.Prefix, Limit: in.Limit, WithDeleted: in.WithDeleted})
		if err != nil {
			return nil, err
		}
		lists[i] = KVFoundHits(found)
	}
	return joinKVHits(lists, in.Limit), nil
}

// KVFoundHits is a search by words' answer as hits: each note with its bm25 score (larger is better).
func KVFoundHits(found []store.KVFound) []KVHit {
	hits := make([]KVHit, len(found))
	for i, f := range found {
		hits[i] = KVHit{KV: f.KV, Score: float32(f.Score)}
	}
	return hits
}
