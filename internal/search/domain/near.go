// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
)

// NearHit is one nearest note: its key (global/ for a global note), its value and its nearness, 0 to 1 by words, the
// cosine by meaning.
type NearHit struct {
	Key, Value string
	Score      float64
}

// NearCutIn is the candidates for one written note, best not yet chosen: the written key as written, whether the
// project is the global notes, the prefixes the keys must be under (a global/ key counts under its bare prefix), the
// limit and the global prefix.
type NearCutIn struct {
	Written      string
	Cands        []NearHit
	Global       bool
	Prefixes     []string
	Limit        int
	GlobalPrefix string
}

// NearCutOut is the nearest notes, best first; nil when none is kept.
type NearCutOut struct{ Hits []NearHit }

// NearCut drops the written note itself and the keys outside the prefixes, then keeps the best Limit (a tie by key).
// The written note is its key in its own scope: global/<key> when the key is written under global/ or into the global
// project, else <key>; the same bare key in the other scope is another note.
func NearCut(in NearCutIn) NearCutOut {
	self := in.Written
	if in.Global && !strings.HasPrefix(in.Written, in.GlobalPrefix) {
		self = in.GlobalPrefix + in.Written
	}
	var keep []NearHit
	for _, c := range in.Cands {
		bare := strings.TrimPrefix(c.Key, in.GlobalPrefix)
		if c.Key == self || !slices.ContainsFunc(in.Prefixes, func(p string) bool { return strings.HasPrefix(bare, p) }) {
			continue
		}
		keep = append(keep, c)
	}
	slices.SortStableFunc(keep, func(a, b NearHit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return NearCutOut{Hits: keep[:min(len(keep), in.Limit)]}
}

// WhyIn is the error that made the meaning search be passed over.
type WhyIn struct{ Err error }

// WhyOut is why, as the answer says it.
type WhyOut struct{ Text string }

// Why says why the meaning search was passed over: its time running out is said plainly (the words answered: no
// "deadline exceeded"), any other failure by its error.
func Why(in WhyIn) WhyOut {
	if errors.Is(in.Err, context.DeadlineExceeded) {
		return WhyOut{Text: "by meaning: no answer within its share of the bound"}
	}
	return WhyOut{Text: "embed: " + in.Err.Error()}
}
