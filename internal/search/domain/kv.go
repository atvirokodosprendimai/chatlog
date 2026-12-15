// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

const (
	// AllVectors asks for every vector there is.
	AllVectors = math.MaxInt
	// PageMin is the least first page of kv_search: one KVLatestWith batch (500 ids), the unit of its cost.
	PageMin = 500
	// PagePerHit is how many candidates the first page holds per wanted hit: about one vector in 40 was a live note in a
	// project's scope on the measured store (8 projects x 5 revisions).
	PagePerHit = 50
	// WidenBy is how much a page that left the answer short grows: the scans grow with the log of the store's size.
	WidenBy = 4
	// MaxQueries bounds the phrasings of one kv search, the query included.
	MaxQueries = 8
)

// FirstPageIn is the limit of a kv search.
type FirstPageIn struct{ Limit int }

// FirstPageOut is how many candidates kv_search reads live first.
type FirstPageOut struct{ N int }

// FirstPage is limit x PagePerHit, at least PageMin; every vector when that would pass the largest int.
func FirstPage(in FirstPageIn) FirstPageOut {
	if in.Limit > AllVectors/PagePerHit {
		return FirstPageOut{N: AllVectors}
	}
	return FirstPageOut{N: max(in.Limit*PagePerHit, PageMin)}
}

// WidenIn is the size of the page that left the answer short.
type WidenIn struct{ K int }

// WidenOut is the next page's size.
type WidenOut struct{ K int }

// Widen is K x WidenBy, or every vector when that would pass the largest int.
func Widen(in WidenIn) WidenOut {
	if in.K > AllVectors/WidenBy {
		return WidenOut{K: AllVectors}
	}
	return WidenOut{K: in.K * WidenBy}
}

// AskSizeIn is the turn of the page loop (from 1) and the first page's size (<= 0 is PageMin).
type AskSizeIn struct{ Turn, Page int }

// AskSizeOut is how many candidates the turn asks for.
type AskSizeOut struct{ K int }

// AskSize is the first page at turn 1, widened once at turn 2, and the rest of the ranking from turn 3 on: a search
// pays at most three scans.
func AskSize(in AskSizeIn) AskSizeOut {
	k := in.Page
	if k <= 0 {
		k = PageMin
	}
	switch {
	case in.Turn <= 1:
		return AskSizeOut{K: k}
	case in.Turn == 2:
		return AskSizeOut{K: Widen(WidenIn{K: k}).K}
	}
	return AskSizeOut{K: AllVectors}
}

// Ranked is one candidate of a ranking: the id of a note's vector and its score.
type Ranked struct {
	ID    int64
	Score float32
}

// UnseenIn is a page of the ranking and the ids read before (nil: none).
type UnseenIn struct {
	Hits []Ranked
	Seen map[int64]bool
}

// UnseenOut is the hits whose id was not read before, in order, and every id read so far. Seen is a new map.
type UnseenOut struct {
	Hits []Ranked
	Seen map[int64]bool
}

// Unseen keeps the first hit of each id not read before.
func Unseen(in UnseenIn) UnseenOut {
	seen := maps.Clone(in.Seen)
	if seen == nil {
		seen = map[int64]bool{}
	}
	var page []Ranked
	for _, h := range in.Hits {
		if !seen[h.ID] {
			seen[h.ID] = true
			page = append(page, h)
		}
	}
	return UnseenOut{Hits: page, Seen: seen}
}

// Cand is one hit of a page with what its live note says: Ref cites the note in the shell's list (the domain never
// holds the note), Live says there is one, Project and Key name it, Used marks a used project's note.
type Cand struct {
	Ref          int
	Project, Key string
	Used, Live   bool
}

// TakeState is what kv_search has taken so far: the refs of the project's own and global notes (at most the limit) and
// of a used project's, each in the ranking's order; Took holds each taken note's (project, key).
type TakeState struct {
	Own, Used []int
	Took      map[[2]string]bool
}

// TakeIn is the state, the next page of the ranking and the limit.
type TakeIn struct {
	State TakeState
	Page  []Cand
	Limit int
}

// TakeOut is the state after the page.
type TakeOut struct{ State TakeState }

// Take walks one page of the ranking: a live used note goes to Used, any other live note to Own while Own is short of
// the limit; a hit with no live note, or of a (project, key) taken before (a revision written between two pages), is
// dropped. The state in is not changed.
func Take(in TakeIn) TakeOut {
	t := TakeState{Own: slices.Clone(in.State.Own), Used: slices.Clone(in.State.Used), Took: maps.Clone(in.State.Took)}
	if t.Took == nil {
		t.Took = map[[2]string]bool{}
	}
	for _, c := range in.Page {
		id := [2]string{c.Project, c.Key}
		if !c.Live || t.Took[id] {
			continue
		}
		if c.Used {
			t.Used = append(t.Used, c.Ref)
			t.Took[id] = true
		} else if len(t.Own) < in.Limit {
			t.Own = append(t.Own, c.Ref)
			t.Took[id] = true
		}
	}
	return TakeOut{State: t}
}

// AnswerIn is the state and the limit.
type AnswerIn struct {
	State TakeState
	Limit int
}

// AnswerOut is the refs of the answer, never nil.
type AnswerOut struct{ Refs []int }

// Answer is Own, then the used notes that fit in what is left of the limit (none when the limit is <= 0).
func Answer(in AnswerIn) AnswerOut {
	out := append([]int{}, in.State.Own...)
	used := in.State.Used
	return AnswerOut{Refs: append(out, used[:max(0, min(len(used), in.Limit-len(out)))]...)}
}

// DoneIn is how many own notes are taken, the limit, whether every vector was seen and how many new hits the page had.
type DoneIn struct {
	Own, Limit int
	All        bool
	Page       int
}

// DoneOut says the page loop ends.
type DoneOut struct{ Done bool }

// Done ends the loop when the own notes fill the limit (the rest of the ranking can only add used notes, and none is
// taken once Own is full), or every vector was seen, or the page was empty (the ask did not grow).
func Done(in DoneIn) DoneOut {
	return DoneOut{Done: in.Own >= in.Limit || in.All || in.Page == 0}
}

// QueriesIn is the phrasings of one kv search.
type QueriesIn struct{ Queries []string }

// QueriesOut is the phrasings without blank strings and without exact repeats, in their order; never nil.
type QueriesOut struct{ Queries []string }

// TooManyError says there are more phrasings than MaxQueries.
type TooManyError struct{ Count, Max int }

func (e *TooManyError) Error() string {
	return fmt.Sprintf("%d phrasings of the question (query and queries, blank and repeated ones not counted), at most %d: send fewer queries", e.Count, e.Max)
}

// Queries drops the blank phrasings and the exact repeats; more than MaxQueries left is a *TooManyError.
func Queries(in QueriesIn) (QueriesOut, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, q := range in.Queries {
		if strings.TrimSpace(q) == "" || seen[q] {
			continue
		}
		seen[q] = true
		out = append(out, q)
	}
	if len(out) > MaxQueries {
		return QueriesOut{}, &TooManyError{Count: len(out), Max: MaxQueries}
	}
	return QueriesOut{Queries: out}, nil
}

// Hit is one found note of one phrasing: Ref cites it in the shell's list, Project and Key name it, Used marks a used
// project's note.
type Hit struct {
	Ref          int
	Project, Key string
	Used         bool
	Score        float32
}

// JoinIn is the answers of several phrasings (each already cut to the limit, own then used) and the limit.
type JoinIn struct {
	Lists [][]Hit
	Limit int
}

// JoinOut is the refs of the joined answer, never nil.
type JoinOut struct{ Refs []int }

// Join joins the answers: one list is returned as it came; more are joined by (project, key) at the best score (the
// first of equal scores stays), the own and global notes by score (ties by key, then project) cut to the limit, then the
// used projects' notes the same way in what is left.
func Join(in JoinIn) JoinOut {
	if len(in.Lists) == 1 {
		refs := make([]int, len(in.Lists[0]))
		for i, h := range in.Lists[0] {
			refs[i] = h.Ref
		}
		return JoinOut{Refs: refs}
	}
	at := map[[2]string]int{}
	var all []Hit
	for _, l := range in.Lists {
		for _, h := range l {
			id := [2]string{h.Project, h.Key}
			i, ok := at[id]
			if !ok {
				at[id] = len(all)
				all = append(all, h)
			} else if h.Score > all[i].Score {
				all[i] = h
			}
		}
	}
	var own, used []Hit
	for _, h := range all {
		if h.Used {
			used = append(used, h)
		} else {
			own = append(own, h)
		}
	}
	best := func(a, b Hit) int {
		if a.Score != b.Score {
			return cmp.Compare(b.Score, a.Score)
		}
		if a.Key != b.Key {
			return strings.Compare(a.Key, b.Key)
		}
		return strings.Compare(a.Project, b.Project)
	}
	slices.SortFunc(own, best)
	slices.SortFunc(used, best)
	refs := []int{}
	for _, h := range own[:max(0, min(len(own), in.Limit))] {
		refs = append(refs, h.Ref)
	}
	for _, h := range used[:max(0, min(len(used), in.Limit-len(refs)))] {
		refs = append(refs, h.Ref)
	}
	return JoinOut{Refs: refs}
}
