// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"math"
	"slices"
	"testing"
)

func ids(hits []Hit) []int64 {
	var out []int64
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

// Nearest: the K best by cosine, ties by the lower id, Skip asked of what would enter, a vector of another length or a zero
// one near nothing, K above the count gives them all.
func TestNearestKeepsTheKBest(t *testing.T) {
	among := []Vec{{1, Unit([]float32{1, 0})}, {2, Unit([]float32{0.8, 0.6})}, {3, Unit([]float32{0.8, -0.6})}, {4, Unit([]float32{0, 1})},
		{5, Unit([]float32{-1, 0})}, {6, Unit([]float32{1, 0, 0})}, {7, Unit([]float32{0, 0})}}
	q := Unit([]float32{1, 0})
	if got := ids(Nearest(NearestIn{Query: q, Among: among, K: 3})); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("top 3: %v (2 and 3 tie at 0.8: the lower id first)", got)
	}
	got := Nearest(NearestIn{Query: q, Among: among, K: 2, Skip: func(id int64) bool { return id == 1 }})
	if !slices.Equal(ids(got), []int64{2, 3}) || math.Abs(float64(got[0].Score)-0.8) > 1e-6 {
		t.Fatalf("skip 1: %v", got)
	}
	if got := ids(Nearest(NearestIn{Query: q, Among: among, K: 10})); !slices.Equal(got, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("all of one length, the zero vector left out: %v", got)
	}
	if Nearest(NearestIn{Query: q, Among: among, K: 0}) != nil || Nearest(NearestIn{Among: among, K: 3}) != nil {
		t.Fatal("K 0 or no query: nothing")
	}
	if Unit([]float32{0, 0}) != nil || Unit([]float32{float32(math.NaN()), 1}) != nil {
		t.Fatal("a zero or NaN vector has no unit")
	}
}
