// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The rag's numbers, the domain's.
const (
	DefaultMinScore = domain.DefaultMinScore
	MaxQuery        = domain.MaxQuery
	MaxRag          = domain.MaxRag
	MaxSimilar      = domain.MaxSimilar
	MaxSolved       = domain.MaxSolved
	SolvedHead      = domain.SolvedHead
)

// Score32 is a cosine as the float64 a minscore is compared with (domain.Score32).
func Score32(s float32) float64 { return domain.Score32(s) }

// Similar is a text with what changes between two runs of one cause taken out (domain.Similar).
func Similar(s string) string { return domain.Similar(s) }

// Found is a note a rag's search found: its key, its score from 0 to 1 (a cosine, or WordScore), and its value (the
// head a deny rag names it with).
type Found = domain.Found

// Solution is a problem's solution a rag says (internal/hook/ragsolved_words.md).
type Solution = domain.Solution

// SolvedLine is how a rag says a problem's solution (domain.SolvedLine).
func SolvedLine(problem string, s Solution) string { return domain.SolvedLine(problem, s) }

// Pick is the keys a rag says: under one of the prefixes (a global/ key read bare; none: every key but the hook notes
// of the roles r and the counters), at or over minscore, each key once at its largest score, best first, ties by key,
// at most MaxRag.
func Pick(found []Found, prefixes []string, minscore float64, r system.Roles) []string {
	return domain.Pick(domain.PickIn{Found: found, Prefixes: prefixes, MinScore: minscore, Hooks: r.Prefix("hooks"), Global: store.GlobalPrefix})
}

// WordScore is how much of a query a note found by words holds: store.WordShare, the one measure of a word hit.
func WordScore(query, key, head string) float64 { return store.WordShare(query, key, head) }

// MinTerms is the fewest terms a word score is over (store.WordShareMin).
const MinTerms = store.WordShareMin
