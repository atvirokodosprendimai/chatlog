// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// KVNearIn asks for the notes nearest each written note of Project: at most Limit per note (0: 3), only keys under
// Prefixes (a global/ key counts under its bare prefix).
type KVNearIn struct {
	Project  string
	Notes    []KVNearNote
	Limit    int
	Prefixes []string
}

// KVNearNote is one written note: its key as written and its value.
type KVNearNote struct {
	Key, Value string
}

// KVNearHit is one nearest note: its key (global/ for a global note), its value and its nearness, 0 to 1 by words, the
// cosine by meaning.
type KVNearHit struct {
	Key, Value string
	Score      float64
}

// KVNearOut is each written key's nearest notes, best first, and what found them (RankedByEmbed, RankedByFTS or
// RankedByNone for no note); Why names why the embedder was passed over.
type KVNearOut struct {
	Near map[string][]KVNearHit
	By   string
	Why  []string
}

// kvNearDefault is how many nearest notes a written note gets when the request names no limit.
const kvNearDefault = 3

// kvNearFTSFetch is how many word matches the fallback reads for one note.
const kvNearFTSFetch = 30

// KVNear finds, for each written note, the live notes nearest it: by meaning (one embed call for every note's
// "key: value", the text kv_search indexes), or, when the embedder or the index is missing or fails, by the value's
// words. The written key itself, in either form, is never its own nearest. ctx bounds the whole lookup.
func (s *Service) KVNear(ctx context.Context, in KVNearIn) (KVNearOut, error) {
	if len(in.Notes) == 0 {
		return KVNearOut{Near: map[string][]KVNearHit{}, By: RankedByNone}, nil
	}
	if in.Limit <= 0 {
		in.Limit = kvNearDefault
	}
	near, err := s.kvNearByMeaning(ctx, in)
	if err == nil {
		return KVNearOut{Near: near, By: RankedByEmbed}, nil
	}
	why := []string{"embed: " + err.Error()}
	near, err = s.kvNearByWords(ctx, in)
	if err != nil {
		return KVNearOut{}, fmt.Errorf("nearest notes by words (%s): %w", why[0], err)
	}
	return KVNearOut{Near: near, By: RankedByFTS, Why: why}, nil
}

func (s *Service) kvNearByMeaning(ctx context.Context, in KVNearIn) (map[string][]KVNearHit, error) {
	m := s.models()
	if m == nil || s.KVVec == nil {
		return nil, errors.New("no embedder or vector index configured")
	}
	texts := make([]string, len(in.Notes))
	for i, n := range in.Notes {
		texts[i] = n.Key + ": " + n.Value
	}
	vecs, err := m.Embed(ctx, texts)
	if err != nil {
		return nil, err
	}
	if len(vecs) != len(texts) {
		return nil, fmt.Errorf("%d vectors for %d notes", len(vecs), len(texts))
	}
	out := map[string][]KVNearHit{}
	for i, n := range in.Notes {
		hits, err := s.KVVec.Query(ctx, vecs[i], s.KVVec.Count())
		if err != nil {
			return nil, err
		}
		rids := make([]int64, len(hits))
		for j, h := range hits {
			rids[j] = h.ID
		}
		live, err := s.Store.KVLatestWith(ctx, in.Project, rids, "", false)
		if err != nil {
			return nil, err
		}
		var cand []KVNearHit
		for _, h := range hits {
			if e, ok := live[h.ID]; ok {
				cand = append(cand, KVNearHit{Key: nearKey(e), Value: e.Value, Score: float64(h.Score)})
			}
		}
		out[n.Key] = nearCut(n.Key, cand, in)
	}
	return out, nil
}

func (s *Service) kvNearByWords(ctx context.Context, in KVNearIn) (map[string][]KVNearHit, error) {
	out := map[string][]KVNearHit{}
	for _, n := range in.Notes {
		found, err := s.Store.KVFind(ctx, store.KVFindIn{Project: in.Project, Query: n.Value, Limit: kvNearFTSFetch})
		if err != nil {
			return nil, err
		}
		var cand []KVNearHit
		for _, f := range found {
			cand = append(cand, KVNearHit{Key: nearKey(f.KV), Value: f.Value, Score: wordShare(n.Value, f.Key, f.Value)})
		}
		out[n.Key] = nearCut(n.Key, cand, in)
	}
	return out, nil
}

// nearKey names a note as a writer would: a global note under global/.
func nearKey(e store.KV) string {
	if e.Project == store.GlobalProject {
		return store.GlobalPrefix + e.Key
	}
	return e.Key
}

// nearCut drops the written key (either form) and keys outside the prefixes, then keeps the best Limit (a tie by key).
func nearCut(written string, cand []KVNearHit, in KVNearIn) []KVNearHit {
	self := strings.TrimPrefix(written, store.GlobalPrefix)
	var keep []KVNearHit
	for _, c := range cand {
		bare := strings.TrimPrefix(c.Key, store.GlobalPrefix)
		if bare == self || !slices.ContainsFunc(in.Prefixes, func(p string) bool { return strings.HasPrefix(bare, p) }) {
			continue
		}
		keep = append(keep, c)
	}
	slices.SortStableFunc(keep, func(a, b KVNearHit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return keep[:min(len(keep), in.Limit)]
}

// wordShare is the share of the query's distinct words that a note's key and head hold, over their number but at least
// wordShareMin, 0 to 1. It is hookon.WordScore's measure, computed here because hookon imports search (a cycle).
func wordShare(query, key, head string) float64 {
	terms := store.Terms(strings.ToLower(query))
	if len(terms) == 0 {
		return 0
	}
	has := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(key+" "+head), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' }) {
		has[w] = true
	}
	held := 0
	for _, t := range terms {
		if has[t] {
			held++
		}
	}
	return float64(held) / float64(max(len(terms), wordShareMin))
}

// wordShareMin is the fewest words a share is over, as hookon.MinTerms: one word alone never scores 1.
const wordShareMin = 4
