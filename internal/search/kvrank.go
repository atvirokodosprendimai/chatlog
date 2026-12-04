// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A rank orders what a walk reached by how well each key fits a context: walk -> score -> rerank -> cut. The score is the
// cosine of the context's vector to the key's stored one ("key: head", as kv_search uses), or, when the embedder does not
// answer, the bm25 of the context's words; the reranker, when asked, reorders the head of the list. Each fallback is named.

// Models is the embedder and the reranker a rank asks: the real one is the configured *tei.Client (tei, reranker); a test
// passes a fake, so no test reaches the network.
type Models interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Rerank(ctx context.Context, query string, texts []string) ([]float32, error)
}

// What ranked a list.
const (
	RankedByRerank = "rerank"
	RankedByEmbed  = "embed"
	RankedByFTS    = "fts"
	RankedByNone   = "none"
)

const (
	// KVRankLimit is how many reached keys a ranked read returns when it names no limit.
	KVRankLimit = 20
	// kvRankEmbedWait bounds the one embed call: past it the words rank instead (an OS wait, so wall time).
	kvRankEmbedWait = 3 * time.Second
	// kvRerankPool is how many of the best the reranker judges.
	kvRerankPool = 50
	// kvRankFTSFetch is how many word matches the fallback reads; a reached key outside them scores 0.
	kvRankFTSFetch = 5000
)

// KVRankIn ranks Reached (in the walk's order) by Context; Rerank also asks the reranker; Limit cuts the answer (zero:
// KVRankLimit). WithDeleted lets a deleted key's last value be scored, as the walk let it be reached.
type KVRankIn struct {
	Project     string
	Reached     []store.Reached
	Context     string
	Rerank      bool
	Limit       int
	WithDeleted bool
}

// KVRankOut is the ranked list, each item with its Score, and what ranked it.
type KVRankOut struct {
	Reached  []store.Reached
	RankedBy string
}

// models is the rank's port: the fake a test set, else the configured client, else none.
func (s *Service) models() Models {
	if s.Models != nil {
		return s.Models
	}
	if s.TEI != nil {
		return s.TEI
	}
	return nil
}

// KVRank scores in.Reached by in.Context, best first (equal scores: the shorter depth, then the walk's order), reranks the
// head when asked, and cuts to the limit. It makes one embed call and at most one rerank call; a model that fails or does
// not answer in time is replaced by the next way down (embed -> fts -> none), and the answer says which ranked.
func (s *Service) KVRank(ctx context.Context, in KVRankIn) (KVRankOut, error) {
	if in.Limit <= 0 {
		in.Limit = KVRankLimit
	}
	out := KVRankOut{Reached: slices.Clone(in.Reached), RankedBy: RankedByNone}
	score, by := s.kvScoreByMeaning(ctx, in)
	if score == nil {
		score, by = s.kvScoreByWords(ctx, in)
	}
	out.RankedBy = by
	for i := range out.Reached {
		v := score[out.Reached[i].Key]
		out.Reached[i].Score = &v
	}
	slices.SortStableFunc(out.Reached, byScore)
	if in.Rerank {
		if s.kvRerank(ctx, in.Context, out.Reached[:min(kvRerankPool, len(out.Reached))]) {
			out.RankedBy = RankedByRerank
		}
	}
	out.Reached = out.Reached[:min(in.Limit, len(out.Reached))]
	return out, nil
}

// byScore puts the higher score first, then the shorter depth; a stable sort keeps the walk's order after that.
func byScore(a, b store.Reached) int {
	return cmp.Or(cmp.Compare(*b.Score, *a.Score), cmp.Compare(a.Depth, b.Depth))
}

// kvScoreByMeaning is the cosine of the context to each reached key's last value; nil when the embedder or the index is not
// there, fails or does not answer within kvRankEmbedWait. A key whose last value has no vector yet scores 0.
func (s *Service) kvScoreByMeaning(ctx context.Context, in KVRankIn) (map[string]float64, string) {
	m := s.models()
	if m == nil || s.KVVec == nil {
		return nil, ""
	}
	ectx, cancel := context.WithTimeout(ctx, kvRankEmbedWait)
	defer cancel()
	vecs, err := m.Embed(ectx, []string{in.Context})
	if err != nil || len(vecs) != 1 {
		return nil, ""
	}
	hits, err := s.KVVec.Query(ctx, vecs[0], s.KVVec.Count())
	if err != nil {
		return nil, ""
	}
	rids := make([]int64, len(hits))
	for i, h := range hits {
		rids[i] = h.ID
	}
	live, err := s.Store.KVLatestWith(ctx, in.Project, rids, "", in.WithDeleted)
	if err != nil {
		return nil, ""
	}
	score := map[string]float64{}
	for _, h := range hits {
		if e, ok := live[h.ID]; ok {
			putScore(score, e, float64(h.Score))
		}
	}
	return score, RankedByEmbed
}

// kvScoreByWords is the bm25 of the context's words in each reached key and head (0 for no match); RankedByNone with no
// scores when the index fails too.
func (s *Service) kvScoreByWords(ctx context.Context, in KVRankIn) (map[string]float64, string) {
	found, err := s.Store.KVFind(ctx, store.KVFindIn{Project: in.Project, Query: in.Context, Limit: kvRankFTSFetch, WithDeleted: in.WithDeleted})
	if err != nil {
		return map[string]float64{}, RankedByNone
	}
	score := map[string]float64{}
	for _, f := range found {
		putScore(score, f.KV, f.Score)
	}
	return score, RankedByFTS
}

// putScore files a note's score under the names the walk can give it: its key, and for a global note also global/<key>
// (a link object written so). A project's own note wins over a global one of the same key in the read, so one score per name.
func putScore(score map[string]float64, e store.KV, v float64) {
	score[e.Key] = v
	if e.Project == store.GlobalProject {
		score[store.GlobalPrefix+e.Key] = v
	}
}

// kvRerank asks the reranker to judge "key: head" of each of head against the context and orders head by its score (equal
// scores: the shorter depth); false, and head untouched, when it is not there, fails or does not answer within rerankWait.
func (s *Service) kvRerank(ctx context.Context, query string, head []store.Reached) bool {
	m := s.models()
	if m == nil || len(head) == 0 {
		return false
	}
	texts := make([]string, len(head))
	for i, r := range head {
		texts[i] = r.Key + ": " + r.Head
	}
	rctx, cancel := context.WithTimeout(ctx, rerankWait)
	defer cancel()
	got, err := m.Rerank(rctx, query, texts)
	if err != nil || len(got) != len(head) {
		return false
	}
	for i := range head {
		v := float64(got[i])
		head[i].Score = &v
	}
	slices.SortStableFunc(head, byScore)
	return true
}
