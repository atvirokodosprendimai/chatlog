// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package eval scores the retrieval variants against a file of real questions: `chatlog eval FILE`.
// The expected exchanges are fixed in the file before any run: this package only counts.
// It is the thin shell: it collects the ranks and times of a variant and hands them as plain values to the pure T in
// internal/eval/domain. It reaches no sibling package, so there is no translate.go.
package eval

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/eval/domain"
)

// Question is one line of the eval file.
type Question struct {
	Q      string   `json:"q"`
	Expect []string `json:"expect"` // uuids of the exchanges that answer it
	Why    string   `json:"why"`
}

// Rank is the 1-based position of the first expected id, 0 when absent.
func Rank(got, expect []string) int {
	return domain.Rank(domain.RankIn{Got: got, Expect: expect}).Rank
}

// Score collects ranks and times of one variant.
type Score struct {
	ranks []int
	times []time.Duration
}

// Add records one question's rank and time.
func (s *Score) Add(rank int, took time.Duration) {
	s.ranks = append(s.ranks, rank)
	s.times = append(s.times, took)
}

// Result is what a variant scored.
type Result = domain.ResultOut

// Result computes the metrics.
func (s *Score) Result() Result {
	return domain.Result(domain.ResultIn{Ranks: s.ranks, Times: s.times})
}
