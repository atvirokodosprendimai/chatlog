// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/eval: over plain values (the ids a variant returned, the ids expected, the
// ranks and times a variant collected) it says the rank of the first expected id and the metrics of a variant (hit at
// 1, hit at 5, mean reciprocal rank, p95 time). It reads no file, store or clock.
//
// Intent: count, never fetch. Invariants: no outside call here; every exported func takes one In by value and returns
// one Out; the inputs are not changed. Promise: the same In gives the same Out.
package domain

import (
	"sort"
	"time"
)

// RankIn is the ids a variant returned, best first, and the ids that answer the question.
type RankIn struct {
	Got, Expect []string
}

// RankOut is the 1-based position of the first returned id that is expected, 0 when none is.
type RankOut struct{ Rank int }

// Rank finds the first returned id that is expected.
func Rank(in RankIn) RankOut {
	for i, g := range in.Got {
		for _, e := range in.Expect {
			if g == e {
				return RankOut{Rank: i + 1}
			}
		}
	}
	return RankOut{}
}

// ResultIn is the rank (0 = not found) and the time of each question of one variant, side by side.
type ResultIn struct {
	Ranks []int
	Times []time.Duration
}

// ResultOut is what a variant scored: the share of questions answered at rank 1 and within 5, the mean reciprocal
// rank, and the 95th percentile of the times. All zero when there is no question.
type ResultOut struct {
	Hit1, Hit5, MRR float64
	P95             time.Duration
}

// Result computes the metrics of a variant.
func Result(in ResultIn) ResultOut {
	var r ResultOut
	if len(in.Ranks) == 0 {
		return r
	}
	for _, k := range in.Ranks {
		if k == 1 {
			r.Hit1++
		}
		if k >= 1 && k <= 5 {
			r.Hit5++
		}
		if k > 0 {
			r.MRR += 1 / float64(k)
		}
	}
	n := float64(len(in.Ranks))
	r.Hit1, r.Hit5, r.MRR = r.Hit1/n, r.Hit5/n, r.MRR/n
	t := append([]time.Duration(nil), in.Times...)
	sort.Slice(t, func(i, j int) bool { return t[i] < t[j] })
	r.P95 = t[min(len(t)-1, (len(t)*95)/100)]
	return r
}
