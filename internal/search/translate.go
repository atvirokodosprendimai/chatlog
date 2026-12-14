// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/search/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// The store, the vector index and the roles are not pure, so the domain never sees them: these funcs map their types
// into the domain's In values and the domain's Out values back. The domain cites a note by its place (Ref) in a list the
// shell keeps.

// unseenIn maps a page of the ranking and the ids read before.
func unseenIn(hits []vector.Hit, seen map[int64]bool) domain.UnseenIn {
	ranked := make([]domain.Ranked, len(hits))
	for i, h := range hits {
		ranked[i] = domain.Ranked{ID: h.ID, Score: h.Score}
	}
	return domain.UnseenIn{Hits: ranked, Seen: seen}
}

// candsOf maps a page of new hits and the live notes read for them: each live note is appended to pool and cited by its
// place there; a hit with no live note is not live.
func candsOf(hits []domain.Ranked, live map[int64]store.KV, pool []KVHit) ([]domain.Cand, []KVHit) {
	page := make([]domain.Cand, len(hits))
	for i, h := range hits {
		if e, ok := live[h.ID]; ok {
			page[i] = domain.Cand{Ref: len(pool), Project: e.Project, Key: e.Key, Used: e.Used, Live: true}
			pool = append(pool, KVHit{KV: e, Score: h.Score})
		}
	}
	return page, pool
}

// hitsAt is the hits at the places refs cite, in that order; never nil.
func hitsAt(pool []KVHit, refs []int) []KVHit {
	out := make([]KVHit, len(refs))
	for i, r := range refs {
		out[i] = pool[r]
	}
	return out
}

// joinIn maps the hits of several phrasings; flat is the list the refs cite.
func joinIn(lists [][]KVHit, limit int) (domain.JoinIn, []KVHit) {
	var flat []KVHit
	in := domain.JoinIn{Lists: make([][]domain.Hit, len(lists)), Limit: limit}
	for i, l := range lists {
		for _, h := range l {
			in.Lists[i] = append(in.Lists[i], domain.Hit{Ref: len(flat), Project: h.Project, Key: h.Key, Used: h.Used, Score: h.Score})
			flat = append(flat, h)
		}
	}
	return in, flat
}

// nearCutIn maps the candidates of one written note and the request.
func nearCutIn(written string, cand []KVNearHit, in KVNearIn) domain.NearCutIn {
	return domain.NearCutIn{Written: written, Cands: cand, Global: in.global, Prefixes: in.Prefixes, Limit: in.Limit, GlobalPrefix: store.GlobalPrefix}
}

// itemsOf maps the reached keys (each with its score set) to items citing their place in list.
func itemsOf(list []store.Reached) []domain.Item {
	items := make([]domain.Item, len(list))
	for i, r := range list {
		items[i] = domain.Item{Ref: i, Key: r.Key, Depth: r.Depth, Old: len(r.SupersededBy) > 0}
		if r.Score != nil {
			items[i].Score = *r.Score
		}
	}
	return items
}

// reorder puts list in the order of items, each with the score the domain gave it.
func reorder(list []store.Reached, items []domain.Item) {
	was := append([]store.Reached(nil), list...)
	for i, it := range items {
		list[i] = was[it.Ref]
		v := it.Score
		list[i].Score = &v
	}
}

// sortByScore orders list by score, best first (equal scores: the shorter depth, then the walk's order); every score is set.
func sortByScore(list []store.Reached) {
	reorder(list, domain.SortByScore(domain.SortIn{Items: itemsOf(list)}).Items)
}

// freshen scales each score of list by its key's freshness as of now and sorts list again (stable); a key with no time in
// times keeps its score. The lasting role is read once for the list.
func freshen(list []store.Reached, times map[string]time.Time, now time.Time, roles system.Roles) {
	in := domain.FreshenIn{Items: itemsOf(list), Times: times, Now: now, Lasting: roles.List("lasting"), GlobalPrefix: store.GlobalPrefix}
	reorder(list, domain.Freshen(in).Items)
}

// demoteSuperseded moves every superseded key after every current one, keeping the order within each, and says how many
// it put below: an old key never outranks the key that replaced it, whatever its score.
func demoteSuperseded(list []store.Reached) int {
	out := domain.Demote(domain.DemoteIn{Items: itemsOf(list)})
	reorder(list, out.Items)
	return out.Demoted
}

// kvFreshWhy is the line rank_why says of the freshness, naming the lasting prefixes when the roles have some.
func kvFreshWhy(roles system.Roles) string {
	return domain.FreshWhy(domain.FreshWhyIn{Lasting: roles.List("lasting")}).Line
}

// reachedKeys is the keys of the reached notes in their order.
func reachedKeys(reached []store.Reached) []string {
	keys := make([]string, len(reached))
	for i, r := range reached {
		keys[i] = r.Key
	}
	return keys
}

// scoresAny says whether any reached key got a score: an index with no vector of them ranks nothing.
func scoresAny(score map[string]float64, reached []store.Reached) bool {
	return domain.AnyScored(domain.AnyScoredIn{Keys: reachedKeys(reached), Scored: score}).Any
}

// rankScopes are the scopes a rank reads its notes in (internal/search/domain.Scopes).
func rankScopes(in KVRankIn) []string {
	return domain.Scopes(domain.ScopesIn{Project: in.Project, GlobalProject: store.GlobalProject, GlobalPrefix: store.GlobalPrefix, Keys: reachedKeys(in.Reached)}).Scopes
}

// fileScores files the notes' scores under the names the walk can give them; a score that is not a finite number is dropped.
func fileScores(ents []domain.Entry[float64]) map[string]float64 {
	return domain.FileScores(domain.FileIn[float64]{Entries: ents, GlobalProject: store.GlobalProject, GlobalPrefix: store.GlobalPrefix}).Values
}
