// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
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
	// KVRerankPool is how many of the best the reranker judges: 50 for a recall. chat_search judges 6
	// because a reranker sharing a GPU with the embedder took 11-20 s for 10 texts; on such a host this rerank may run out
	// rerankWait, and the answer then says so (ranked_by embed or fts, why: rerank ...).
	KVRerankPool = 50
	// kvRankFTSFetch is how many word matches the fallback reads; a reached key outside them scores 0.
	kvRankFTSFetch = 5000
)

// KVRankIn ranks Reached (in the walk's order) by Context; Rerank also asks the reranker; Limit cuts the answer (zero:
// KVRankLimit). WithDeleted lets a deleted key's last value be scored, as the walk let it be reached. Now is the read's
// clock: each score is demoted by the age of its key's last write as of Now (zero: no demotion).
type KVRankIn struct {
	Project     string
	Reached     []store.Reached
	Context     string
	Rerank      bool
	Limit       int
	WithDeleted bool
	Now         time.Time
}

// KVRankOut is the ranked list, each item with its Score, and what ranked it. Why says why a way was passed over (the
// embedder's or the reranker's error), so a fallback is never silent.
type KVRankOut struct {
	Reached  []store.Reached
	RankedBy string
	Why      []string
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
// not answer in time is replaced by the next way down (embed -> fts -> none), and the answer says which ranked. The
// store's roles say which keys age slowly (lasting); roles that cannot be read are the defaults, and a line says why.
func (s *Service) KVRank(ctx context.Context, in KVRankIn) (KVRankOut, error) {
	if in.Limit <= 0 {
		in.Limit = KVRankLimit
	}
	out := KVRankOut{Reached: slices.Clone(in.Reached)}
	roles, err := s.Store.Roles(ctx)
	if err != nil {
		out.Why = append(out.Why, "roles: "+err.Error())
	}
	score, err := s.kvScoreByMeaning(ctx, in)
	by := RankedByEmbed
	if err == nil && !scoresAny(score, in.Reached) {
		err = errors.New("no reached key has a vector yet")
	}
	if err != nil {
		out.Why = append(out.Why, "embed: "+err.Error())
		if score, err = s.kvScoreByWords(ctx, in); err != nil {
			out.Why = append(out.Why, "fts: "+err.Error())
			score, by = map[string]float64{}, RankedByNone
		} else {
			by = RankedByFTS
		}
	}
	out.RankedBy = by
	for i := range out.Reached {
		v := score[out.Reached[i].Key]
		out.Reached[i].Score = &v
	}
	slices.SortStableFunc(out.Reached, byScore)
	var times map[string]time.Time
	if !in.Now.IsZero() && len(out.Reached) > 0 {
		if times, err = s.kvTimes(ctx, in); err != nil {
			out.Why = append(out.Why, "fresh: "+err.Error())
		} else {
			out.Why = append(out.Why, kvFreshWhy(roles))
			freshen(out.Reached, times, in.Now, roles)
		}
	}
	demoted := demoteSuperseded(out.Reached) // after the freshness: an old key stays below its successor whatever its age
	if in.Rerank {
		head := out.Reached[:min(KVRerankPool, len(out.Reached))]
		if err := s.kvRerank(ctx, in.Context, head); err != nil {
			out.Why = append(out.Why, "rerank: "+err.Error())
		} else {
			out.RankedBy = RankedByRerank
			freshen(head, times, in.Now, roles) // the reranker's scores are new: they age as the first ones did
			demoteSuperseded(out.Reached)
		}
	}
	if demoted > 0 {
		out.Why = append(out.Why, fmt.Sprintf("superseded: %d ranked below the current keys", demoted))
	}
	out.Reached = out.Reached[:min(in.Limit, len(out.Reached))]
	return out, nil
}

// demoteSuperseded moves every superseded key after every current one, keeping the order within each, and says how many
// it put below: an old key never outranks the key that replaced it, whatever its score.
func demoteSuperseded(list []store.Reached) int {
	old := func(r store.Reached) int { return min(len(r.SupersededBy), 1) }
	slices.SortStableFunc(list, func(a, b store.Reached) int { return cmp.Compare(old(a), old(b)) })
	n := 0
	for _, r := range list {
		n += old(r)
	}
	return n
}

// A score is demoted by the age of its key's last write, softly, never cut: score x 1/(1 + age_days/30); a key under a
// lasting prefix of the roles stays true until superseded, so it ages six times slower (age_days/180). A negative score is
// divided by the factor instead, so an older key always ranks lower than the same score written later.
const (
	kvFreshDays        = 30.0
	kvFreshDaysLasting = 180.0
)

// kvFreshWhy is the line rank_why says of the freshness, naming the lasting prefixes when the roles have some.
func kvFreshWhy(roles system.Roles) string {
	lasting := ""
	if l := roles.List("lasting"); len(l) > 0 {
		lasting = " (" + strings.Join(l, " ") + ": age_days/180)"
	}
	return "fresh: each score x 1/(1 + age_days/30) by its key's last write" + lasting + "; a negative score divided"
}

// kvFresh is the factor of a key of this age: 1 when new, a half at 30 days (180 for a key under one of lasting, the
// lasting role's list), never 0. A key under global/ counts under its bare prefix.
func kvFresh(lasting []string, key string, age time.Duration) float64 {
	days, h, bare := max(age, 0).Hours()/24, kvFreshDays, strings.TrimPrefix(key, store.GlobalPrefix)
	if slices.ContainsFunc(lasting, func(p string) bool { return strings.HasPrefix(bare, p) }) {
		h = kvFreshDaysLasting
	}
	return 1 / (1 + days/h)
}

// freshen scales each score of list by its key's freshness as of now and sorts list again (byScore, stable); a key with no
// time in times keeps its score. The lasting role is read once for the list.
func freshen(list []store.Reached, times map[string]time.Time, now time.Time, roles system.Roles) {
	if times == nil {
		return
	}
	lasting := roles.List("lasting")
	for i := range list {
		t, ok := times[list[i].Key]
		if !ok || list[i].Score == nil {
			continue
		}
		v, f := *list[i].Score, kvFresh(lasting, list[i].Key, now.Sub(t))
		if v >= 0 {
			v *= f
		} else {
			v /= f
		}
		list[i].Score = &v
	}
	slices.SortStableFunc(list, byScore)
}

// kvTimes is the time of each reached key's last write, under the names the walk gives it (as the scores are filed).
func (s *Service) kvTimes(ctx context.Context, in KVRankIn) (map[string]time.Time, error) {
	keys := make([]string, len(in.Reached))
	for i, r := range in.Reached {
		keys[i] = r.Key
	}
	t := newNamed[time.Time]()
	for _, scope := range rankScopes(in) {
		got, err := s.Store.KVReadFull(ctx, scope, keys, nil, in.Now, in.WithDeleted, false) // the notes as they stood at the read
		if err != nil {
			return nil, err
		}
		for _, e := range got {
			t.put(e, e.Time)
		}
	}
	return t.v, nil
}

// byScore puts the higher score first, then the shorter depth; a stable sort keeps the walk's order after that.
func byScore(a, b store.Reached) int {
	return cmp.Or(cmp.Compare(*b.Score, *a.Score), cmp.Compare(a.Depth, b.Depth))
}

// scoresAny says whether any reached key got a score: an index with no vector of them ranks nothing.
func scoresAny(score map[string]float64, reached []store.Reached) bool {
	return slices.ContainsFunc(reached, func(r store.Reached) bool { _, ok := score[r.Key]; return ok })
}

// kvScoreByMeaning is the cosine of the context to each reached key's last value; an error when the embedder or the index
// is not there, fails or does not answer within kvRankEmbedWait. A key whose last value has no vector yet has no score.
func (s *Service) kvScoreByMeaning(ctx context.Context, in KVRankIn) (map[string]float64, error) {
	m := s.models()
	if m == nil {
		return nil, errors.New("no embedder or vector index configured")
	}
	has, err := s.kvAnyVectors(ctx)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, errors.New("no embedder or vector index configured")
	}
	ectx, cancel := context.WithTimeout(ctx, kvRankEmbedWait)
	defer cancel()
	vecs, err := m.Embed(ectx, []string{in.Context})
	if err != nil {
		return nil, err
	}
	if len(vecs) != 1 {
		return nil, fmt.Errorf("%d vectors for one context", len(vecs))
	}
	chunks, err := s.kvChunks(ctx, len(vecs[0]))
	if err != nil {
		return nil, err
	}
	if !chunks && s.KVVec == nil {
		return nil, errors.New("no embedder or vector index configured")
	}
	hits, _, err := s.kvCandidates(ctx, vecs[0], allVectors, chunks)
	if err != nil {
		return nil, err
	}
	rids := make([]int64, len(hits))
	for i, h := range hits {
		rids[i] = h.ID
	}
	sc := newScores()
	for _, scope := range rankScopes(in) {
		live, err := s.Store.KVLatestWith(ctx, scope, rids, "", in.WithDeleted)
		if err != nil {
			return nil, err
		}
		for _, h := range hits {
			if e, ok := live[h.ID]; ok {
				sc.put(e, float64(h.Score))
			}
		}
	}
	return sc.v, nil
}

// kvScoreByWords is the bm25 of the context's words in each reached key and head (no score for no match).
func (s *Service) kvScoreByWords(ctx context.Context, in KVRankIn) (map[string]float64, error) {
	sc := newScores()
	for _, scope := range rankScopes(in) {
		found, err := s.Store.KVFind(ctx, store.KVFindIn{Project: scope, Query: in.Context, Limit: kvRankFTSFetch, WithDeleted: in.WithDeleted})
		if err != nil {
			return nil, err
		}
		for _, f := range found {
			sc.put(f.KV, f.Score)
		}
	}
	return sc.v, nil
}

// rankScopes are the scopes a rank reads its notes in: the read's project, whose own note of a key hides a global note of
// the same key, and the global notes alone too when the walk reached a key written global/<key>, so that note scores as
// itself. The project's scope comes first: its own notes claim their keys before a global note can.
func rankScopes(in KVRankIn) []string {
	scopes := []string{in.Project}
	if in.Project != store.GlobalProject && slices.ContainsFunc(in.Reached, func(r store.Reached) bool { return strings.HasPrefix(r.Key, store.GlobalPrefix) }) {
		scopes = append(scopes, store.GlobalProject)
	}
	return scopes
}

// named files a value of each note under the names the walk can give it: its key, and for a global note also global/<key>
// (a link object written so). A project's own note wins its key over a global note of the same key, whatever the order.
type named[T any] struct {
	v   map[string]T
	own map[string]bool
}

func newNamed[T any]() named[T] { return named[T]{v: map[string]T{}, own: map[string]bool{}} }

func (s named[T]) put(e store.KV, v T) {
	if e.Project != store.GlobalProject {
		s.v[e.Key], s.own[e.Key] = v, true
		return
	}
	s.v[store.GlobalPrefix+e.Key] = v
	if !s.own[e.Key] {
		s.v[e.Key] = v
	}
}

// scores are the notes' scores, named so; a score that is not a finite number is dropped (JSON cannot carry it).
type scores struct{ named[float64] }

func newScores() scores { return scores{newNamed[float64]()} }

func (s scores) put(e store.KV, v float64) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	s.named.put(e, v)
}

// kvRerank asks the reranker to judge "key: head" of each of head against the context and orders head by its score (equal
// scores: the shorter depth); an error, and head untouched, when it is not there, fails, gives a score that is not a finite
// number or does not answer within rerankWait.
func (s *Service) kvRerank(ctx context.Context, query string, head []store.Reached) error {
	m := s.models()
	if m == nil {
		return errors.New("no reranker configured")
	}
	if len(head) == 0 {
		return nil
	}
	texts := make([]string, len(head))
	for i, r := range head {
		texts[i] = r.Key + ": " + r.Head
	}
	rctx, cancel := context.WithTimeout(ctx, rerankWait)
	defer cancel()
	got, err := m.Rerank(rctx, query, texts)
	if err != nil {
		return err
	}
	if len(got) != len(head) {
		return fmt.Errorf("%d scores for %d texts", len(got), len(head))
	}
	for _, g := range got {
		if v := float64(g); math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("a score that is not a finite number")
		}
	}
	for i := range head {
		v := float64(got[i])
		head[i].Score = &v
	}
	slices.SortStableFunc(head, byScore)
	return nil
}
