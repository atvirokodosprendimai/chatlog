// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// readF32 reads a raw little-endian float32 file: the format of chunks.vec.
func readF32(t *testing.T, path string) ([]float32, []byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v, b
}

// testdata/chunks holds real bge-m3 vectors of kv rows (kv-<rid>.f32) picked at ranks 1, 2, 3, 10, 100, 1000, 5000
// and 20000 of a real query's (query.f32) hits in a store of 20960 notes; ranks 1-3 are one note in three projects, so
// their vectors are equal and only the tie order tells them apart. The nearest chunks come back as the pure scan of the
// old path (vector.Nearest: cosine high to low, ties by the lower id) orders them, with the same cosine.
func TestNearChunksAnswersTheNearestParentsInTheOrderOfThePureScan(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	query, _ := readF32(t, "testdata/chunks/query.f32")
	files, err := filepath.Glob("testdata/chunks/kv-*.f32")
	if err != nil || len(files) != 8 {
		t.Fatalf("fixture: %v %v", files, err)
	}
	var among []vector.Vec
	for _, f := range files {
		id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "kv-"), ".f32"), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		v, raw := readF32(t, f)
		if _, err := st.w.ExecContext(ctx, `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, 'kv', ?)`, id, raw); err != nil {
			t.Fatal(err)
		}
		among = append(among, vector.Vec{ID: id, Unit: vector.Unit(v)})
	}
	// an exchange chunk with the nearest vector of all: another kind, never a kv answer
	_, best := readF32(t, "testdata/chunks/kv-18788.f32")
	if _, err := st.w.ExecContext(ctx, `INSERT INTO chunks(parent_id, kind, vec) VALUES(1, 'exchange', ?)`, best); err != nil {
		t.Fatal(err)
	}

	want := vector.Nearest(vector.NearestIn{Query: vector.Unit(query), Among: among, K: 5})
	got, err := st.NearChunks(ctx, NearChunksIn{Kind: "kv", Query: query, K: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d hits %+v, want %d %+v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i].ParentID != want[i].ID || math.Abs(float64(got[i].Score-want[i].Score)) > 1e-4 {
			t.Errorf("hit %d: got %d %.6f, want %d %.6f", i, got[i].ParentID, got[i].Score, want[i].ID, want[i].Score)
		}
	}
	if got, err := st.NearChunks(ctx, NearChunksIn{Kind: "kv", Query: query, K: 0}); err != nil || len(got) != 0 {
		t.Fatalf("K 0: %+v %v", got, err)
	}
	if got, err := st.NearChunks(ctx, NearChunksIn{Kind: "kv", Query: query, K: -1}); err != nil || len(got) != 0 {
		t.Fatalf("K -1: %+v %v", got, err)
	}
	if got, err := st.NearChunks(ctx, NearChunksIn{Kind: "kv", K: 5}); err != nil || len(got) != 0 {
		t.Fatalf("empty query: %+v %v", got, err)
	}
	if got, err := st.NearChunks(ctx, NearChunksIn{Kind: "exchange", Query: query, K: 5}); err != nil || len(got) != 1 || got[0].ParentID != 1 {
		t.Fatalf("exchange kind: %+v %v", got, err)
	}
}
