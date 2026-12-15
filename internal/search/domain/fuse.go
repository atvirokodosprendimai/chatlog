// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of internal/search: the fusion of two ranked id lists, the page sizes and the walk of a
// kv search over a ranking, the join of several phrasings' answers, the cut of the nearest notes, and the order and
// freshness of a ranked kv read. It reads no store, index, model or clock: every value it needs comes in (the time as a
// value), and the shell in internal/search maps its store and index types to the In structs here (translate.go).
//
// Intent: decide what a search returns from what the ports gave. Invariants: only the standard allowlist is imported;
// every exported func takes one In by value and returns one Out (and an error when it can fail); the order of a result,
// ties included, is the order the package gave before the split. Promise: the same In gives the same Out.
package domain

import (
	"sort"
	"strings"
)

// RRFK is the constant of reciprocal rank fusion: a hit at rank r (from 0) scores 1/(RRFK+r+1) in one list.
const RRFK = 60

// FuseIn is the ranked id lists to fuse, each best first.
type FuseIn struct{ Lists [][]int64 }

// FuseOut is the fused ids, best first.
type FuseOut struct{ IDs []int64 }

// Fuse is reciprocal rank fusion: ids by the sum of 1/(RRFK+rank), ties by id so a run repeats. Never nil.
func Fuse(in FuseIn) FuseOut {
	score := map[int64]float64{}
	for _, l := range in.Lists {
		for i, id := range l {
			score[id] += 1 / float64(RRFK+i+1)
		}
	}
	out := make([]int64, 0, len(score))
	for id := range score {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool {
		if score[out[i]] != score[out[j]] {
			return score[out[i]] > score[out[j]]
		}
		return out[i] < out[j]
	})
	return FuseOut{IDs: out}
}

// RankScoresIn is the ids in their fused order.
type RankScoresIn struct{ IDs []int64 }

// RankScoresOut is each id's reciprocal rank score at its place in the list.
type RankScoresOut struct{ Scores map[int64]float64 }

// RankScores gives the id at place i the score 1/(RRFK+i+1).
func RankScores(in RankScoresIn) RankScoresOut {
	scores := make(map[int64]float64, len(in.IDs))
	for i, id := range in.IDs {
		scores[id] = 1 / float64(RRFK+i+1)
	}
	return RankScoresOut{Scores: scores}
}

// WindowIn is a text, the terms to find in it and the size of the window in bytes.
type WindowIn struct {
	Text  string
	Terms []string
	N     int
}

// WindowOut is the window, lower case; empty when no term occurs.
type WindowOut struct{ Text string }

// Window returns the N bytes of the text holding the most occurrences of the terms (a term of one byte is ignored);
// empty when none occurs.
func Window(in WindowIn) WindowOut {
	lower := strings.ToLower(in.Text)
	var pos []int
	for _, t := range in.Terms {
		t = strings.ToLower(t)
		if len(t) < 2 {
			continue
		}
		for from := 0; ; {
			i := strings.Index(lower[from:], t)
			if i < 0 {
				break
			}
			pos = append(pos, from+i)
			from += i + len(t)
		}
	}
	if len(pos) == 0 {
		return WindowOut{}
	}
	sort.Ints(pos)
	best, bestAt, lo := 0, pos[0], 0
	for hi, p := range pos {
		for p-pos[lo] >= in.N {
			lo++
		}
		if hi-lo+1 > best {
			best, bestAt = hi-lo+1, pos[lo]
		}
	}
	start := max(0, bestAt-in.N/8)
	end := min(len(lower), start+in.N)
	return WindowOut{Text: strings.ToValidUTF8(lower[start:end], "")}
}
