// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"context"
	"math"
	"os"
	"path/filepath"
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

// OpenRead is a reader beside the writer: a directory that is not there is an error, not created; a collection the
// writer made is read, its vectors by id, an id without one left out.
func TestOpenReadCreatesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kv-vectors")
	if _, err := OpenRead(dir); err == nil {
		t.Fatal("no directory: an error")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("OpenRead created %s: %v", dir, err)
	}
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(context.Background(), 7, []float32{3, 4}); err != nil {
		t.Fatal(err)
	}
	r, err := OpenRead(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(context.Background(), []int64{7, 8})
	if err != nil || len(got) != 1 || math.Abs(float64(got[7][0])-0.6) > 1e-6 {
		t.Fatalf("%v %v (stored as a unit vector)", got, err)
	}
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRead(empty); err == nil {
		t.Fatal("a directory with no collection: an error")
	}
}
