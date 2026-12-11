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
	"sync"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// KVNearIn asks for the notes nearest each written note of Project: at most Limit per note (0: 3), only keys under
// Prefixes (a global/ key counts under its bare prefix).
type KVNearIn struct {
	Project  string
	Notes    []KVNearNote
	Limit    int
	Prefixes []string
	global   bool // set by KVNear: the project resolves to the global notes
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

// KVNear finds, for each written note, the live notes nearest it (kvnear_words.md): by meaning (one embed call for
// every note's "key: value", the text kv_search indexes) and, started beside it, by the value's words. The words are
// the answer when the embedder or the index is missing, fails or does not answer within its share of ctx, and for each
// note the meaning search answered nothing for (its neighbours have no vector yet: the server gives notes their
// vectors at its next interval). The written key itself, in either form, is never its own nearest. ctx bounds the
// whole lookup; the word search is always waited for, so nothing it started outlives the call.
func (s *Service) KVNear(ctx context.Context, in KVNearIn) (KVNearOut, error) {
	if len(in.Notes) == 0 {
		return KVNearOut{Near: map[string][]KVNearHit{}, By: RankedByNone}, nil
	}
	project, err := s.Store.ResolveProject(ctx, in.Project)
	if err != nil {
		return KVNearOut{}, err
	}
	in.global = project == store.GlobalProject
	if in.Limit <= 0 {
		in.Limit = kvNearDefault
	}
	wctx, stop := context.WithCancel(ctx)
	words := make(chan nearPart, 1) // one send, never blocked: the goroutine ends whether or not it is read
	go func(in KVNearIn) {
		var p nearPart
		defer func() { // a panic here would kill the server (no request goroutine to unwind to): it is the part's error
			if r := recover(); r != nil {
				p = nearPart{err: fmt.Errorf("nearest notes by words: panic: %v", r)}
			}
			words <- p
		}()
		p.near, p.err = s.kvNearByWords(wctx, in)
	}(in)
	await := sync.OnceValue(func() nearPart { return <-words })
	defer func() { // every way out, a panic of the meaning search too: the words are stopped and waited for
		stop()
		await()
	}()
	mctx, cancel := s.nearShare(ctx)
	near, err := s.kvNearByMeaning(mctx, in)
	cancel()
	var none []KVNearNote
	if err == nil {
		for _, n := range in.Notes {
			if len(near[n.Key]) == 0 {
				none = append(none, n)
			}
		}
		if len(none) == 0 { // the deferred stop and wait end the words: their result and error are not needed
			return KVNearOut{Near: near, By: RankedByEmbed}, nil
		}
	}
	w := await()
	if err != nil {
		why := []string{meaningWhy(err)}
		if w.err != nil {
			return KVNearOut{}, fmt.Errorf("nearest notes by words (%s): %w", why[0], w.err)
		}
		return KVNearOut{Near: w.near, By: RankedByFTS, Why: why}, nil
	}
	if w.err != nil {
		return KVNearOut{}, fmt.Errorf("nearest notes by words (no vector near %s): %w", none[0].Key, w.err)
	}
	var why []string
	for _, n := range none {
		near[n.Key] = w.near[n.Key]
		why = append(why, "embed: no note with a vector near "+n.Key+" (vectors come at the server's next interval)")
	}
	return KVNearOut{Near: near, By: RankedByFTS, Why: why}, nil
}

// nearPart is one search's answer, sent once over its own channel.
type nearPart struct {
	near map[string][]KVNearHit
	err  error
}

// meaningWhy is why the meaning search was passed over, as the answer says it: its time running out is said plainly
// (the words answered: no "deadline exceeded"), any other failure by its error.
func meaningWhy(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "by meaning: no answer within its share of the bound"
	}
	return "embed: " + err.Error()
}

func (s *Service) kvNearByMeaning(ctx context.Context, in KVNearIn) (map[string][]KVNearHit, error) {
	// ctx is the meaning search's own share of the bound (meaningCtx): the embed, the vector query and the live read.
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
	chunks, err := s.kvChunks(ctx, len(vecs[0]))
	if err != nil {
		return nil, err
	}
	if !chunks && s.KVVec == nil {
		return nil, errors.New("no embedder or vector index configured")
	}
	hits := make([][]vector.Hit, len(in.Notes)) // each note's nearest vectors, then one read of the live notes for all
	seen := map[int64]bool{}
	var rids []int64
	for i := range in.Notes {
		h, _, err := s.kvCandidates(ctx, vecs[i], allVectors, chunks)
		if err != nil {
			return nil, err
		}
		hits[i] = h
		for _, x := range h {
			if !seen[x.ID] {
				seen[x.ID] = true
				rids = append(rids, x.ID)
			}
		}
	}
	live, err := s.nearReads().KVLatestWith(ctx, in.Project, rids, "", false)
	if err != nil {
		return nil, err
	}
	out := map[string][]KVNearHit{}
	for i, n := range in.Notes {
		var cand []KVNearHit
		for _, h := range hits[i] {
			if e, ok := live[h.ID]; ok {
				cand = append(cand, KVNearHit{Key: nearKey(e), Value: e.Value, Score: float64(h.Score)})
			}
		}
		out[n.Key] = nearCut(n.Key, cand, in)
	}
	return out, nil
}

func (s *Service) kvNearByWords(ctx context.Context, in KVNearIn) (map[string][]KVNearHit, error) {
	prefixes := in.Prefixes
	if len(prefixes) == 0 {
		prefixes = []string{""}
	}
	out := map[string][]KVNearHit{}
	for _, n := range in.Notes {
		var cand []KVNearHit
		seen := map[string]bool{}
		for _, p := range prefixes { // a search per shelf: better matches on other shelves never crowd its notes out
			found, err := s.nearReads().KVFind(ctx, store.KVFindIn{Project: in.Project, Query: n.Value, Prefix: p, Limit: kvNearFTSFetch})
			if err != nil {
				return nil, err
			}
			for _, f := range found {
				if k := nearKey(f.KV); !seen[k] {
					seen[k] = true
					cand = append(cand, KVNearHit{Key: k, Value: f.Value, Score: store.WordShare(n.Value, f.Key, f.Value)})
				}
			}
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

// nearCut drops the written note itself and keys outside the prefixes, then keeps the best Limit (a tie by key). The
// written note is its key in its own scope, named as nearKey names it: global/<key> when the key is written under
// global/ or into the global project, else <key>; the same bare key in the other scope is another note (a project
// rule/x beside global/rule/x may contradict it).
func nearCut(written string, cand []KVNearHit, in KVNearIn) []KVNearHit {
	self := written
	if in.global && !strings.HasPrefix(written, store.GlobalPrefix) {
		self = store.GlobalPrefix + written
	}
	var keep []KVNearHit
	for _, c := range cand {
		bare := strings.TrimPrefix(c.Key, store.GlobalPrefix)
		if c.Key == self || !slices.ContainsFunc(in.Prefixes, func(p string) bool { return strings.HasPrefix(bare, p) }) {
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

// embedShare is the part of the caller's remaining time the meaning search (the embed call, the vector query and the
// live read) may take, in quarters: the word search runs beside it for the whole time, and the answer is not held for
// a meaning search that will not come.
const embedShare = 3

// meaningCtx bounds the meaning search to embedShare quarters of the time ctx has left (an OS wait: wall time); a ctx
// with no deadline gives it none of its own.
func meaningCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	dl, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, time.Now().Add(time.Until(dl)*embedShare/4))
}

// NearReads is what KVNear reads of the store: the notes by words (KVFind) and the live notes behind the nearest
// vectors (KVLatestWith). *store.Store is one.
type NearReads interface {
	KVFind(ctx context.Context, in store.KVFindIn) ([]store.KVFound, error)
	KVLatestWith(ctx context.Context, project string, rids []int64, prefix string, withDeleted bool) (map[int64]store.KV, error)
}

// nearReads is Service.NearReads, else Service.Store.
func (s *Service) nearReads() NearReads {
	if s.NearReads != nil {
		return s.NearReads
	}
	return s.Store
}

// nearShare is the meaning search's ctx: Service.NearShare's, else meaningCtx's (the wall clock).
func (s *Service) nearShare(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.NearShare != nil {
		return s.NearShare(ctx)
	}
	return meaningCtx(ctx)
}
