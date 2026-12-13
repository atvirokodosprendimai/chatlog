// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// f32 is n floats of zero as a blob: the store looks only at a vector's length.
func f32(n int) []byte { return make([]byte, 4*n) }

// TestCopyChunksCountsOwnParents: a copy writes new rows, keeps a row already there, and Present counts the batch's own
// parents, never another parent's row.
func TestCopyChunksCountsOwnParents(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CopyChunks(ctx, CopyIn{Kind: ChunkExchange, Items: []Chunk{{1, f32(1024)}, {99, f32(1024)}}}); err != nil {
		t.Fatal(err)
	}
	out, err := s.CopyChunks(ctx, CopyIn{Kind: ChunkExchange, Items: []Chunk{{1, f32(1024)}, {2, f32(1024)}, {3, f32(1024)}}})
	if err != nil {
		t.Fatal(err)
	}
	if out != (CopyOut{Copied: 2, Present: 3}) {
		t.Fatalf("got %+v, want copied 2 (1 kept), present 3 (row 99 is not the batch's)", out)
	}
	if n, err := s.ChunkCount(ctx, ChunkExchange); err != nil || n != 4 {
		t.Fatalf("count %d %v, want 4", n, err)
	}
	if n, err := s.ChunkCount(ctx, ChunkKV); err != nil || n != 0 {
		t.Fatalf("kv count %d %v, want 0: kinds are apart", n, err)
	}
}

// TestPutChunksRefuses: each refusal names what is wrong and writes nothing of the batch.
func TestPutChunksRefuses(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CopyChunks(ctx, CopyIn{Kind: ChunkKV, Items: []Chunk{{7, f32(1024)}}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		in   CopyIn
		want string
	}{
		{"unknown kind", CopyIn{Kind: "exchanges", Items: []Chunk{{1, f32(1024)}}}, `kind "exchanges"`},
		{"parent twice", CopyIn{Kind: ChunkExchange, Items: []Chunk{{5, f32(1024)}, {5, f32(1024)}}}, "exchange 5 given twice"},
		{"empty", CopyIn{Kind: ChunkExchange, Items: []Chunk{{6, nil}}}, "exchange 6: 0 bytes"},
		{"torn", CopyIn{Kind: ChunkExchange, Items: []Chunk{{6, make([]byte, 6)}}}, "exchange 6: 6 bytes"},
		{"1023 floats", CopyIn{Kind: ChunkKV, Items: []Chunk{{8, f32(1024)}, {9, f32(1023)}}}, "kv 9: 4092 bytes"},
		{"1025 floats", CopyIn{Kind: ChunkExchange, Items: []Chunk{{10, f32(1025)}}}, "exchange 10: 4100 bytes"},
	} {
		if _, err := s.CopyChunks(ctx, c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want it to say %q", c.name, err, c.want)
		}
	}
	for kind, want := range map[string]int64{ChunkExchange: 0, ChunkKV: 1} {
		if n, err := s.ChunkCount(ctx, kind); err != nil || n != want {
			t.Errorf("%s: %d rows after the refusals (%v), want %d: a refused batch writes nothing", kind, n, err, want)
		}
	}
}

// TestVectorsMigratedRow: absent until set; set holds the count.
func TestVectorsMigratedRow(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, ok, err := s.VectorsMigrated(ctx, ChunkKV); err != nil || ok {
		t.Fatalf("fresh file: migrated %v %v, want false", ok, err)
	}
	if err := s.SetVectorsMigrated(ctx, ChunkKV, 26461); err != nil {
		t.Fatal(err)
	}
	if n, ok, err := s.VectorsMigrated(ctx, ChunkKV); err != nil || !ok || n != 26461 {
		t.Fatalf("after set: %d %v %v", n, ok, err)
	}
	if _, ok, err := s.VectorsMigrated(ctx, ChunkExchange); err != nil || ok {
		t.Fatalf("the other kind: migrated %v %v, want false", ok, err)
	}
}

// madeUpVec is dim made-up floats from a fixed seed: every run, host and order sees the same vector.
func madeUpVec(seed uint64, dim int) []float32 {
	r := rand.New(rand.NewPCG(seed, 1))
	v := make([]float32, dim)
	for i := range v {
		v[i] = float32(r.NormFloat64())
	}
	return v
}

// toward is w parts of a and 1-w parts of b: the larger w, the nearer to a.
func toward(a, b []float32, w float32) []float32 {
	v := make([]float32, len(a))
	for i := range v {
		v[i] = w*a[i] + (1-w)*b[i]
	}
	return v
}

// vecBlob is a vector in the form chunks.vec holds: little-endian float32.
func vecBlob(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(x))
	}
	return b
}

// Eight made-up kv vectors at falling nearness to a made-up query; ids 11-13 hold one vector (one note in three
// projects), so only the tie order tells them apart. The nearest chunks come back as the pure scan of the old path
// (vector.Nearest: cosine high to low, ties by the lower id) orders them, with the same cosine.
func TestNearChunksAnswersTheNearestParentsInTheOrderOfThePureScan(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const dim = 1024
	query := madeUpVec(1, dim)
	tie := toward(query, madeUpVec(2, dim), 0.9)
	notes := map[int64][]float32{13: tie, 11: tie, 12: tie}
	for i, w := range []float32{0.7, 0.5, 0.3, 0.1, 0} {
		notes[int64(20+i)] = toward(query, madeUpVec(uint64(10+i), dim), w)
	}
	var among []vector.Vec
	for id, v := range notes {
		if _, err := st.w.ExecContext(ctx, `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, 'kv', ?)`, id, vecBlob(v)); err != nil {
			t.Fatal(err)
		}
		among = append(among, vector.Vec{ID: id, Unit: vector.Unit(v)})
	}
	// an exchange chunk with the nearest vector of all: another kind, never a kv answer
	if _, err := st.w.ExecContext(ctx, `INSERT INTO chunks(parent_id, kind, vec) VALUES(1, 'exchange', ?)`, vecBlob(query)); err != nil {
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
	// the order itself, stated: the tie by the lower id, then falling nearness; a tie bug shared with Nearest fails here
	if ids := []int64{11, 12, 13, 20, 21}; len(got) != len(ids) || got[0].ParentID != ids[0] || got[1].ParentID != ids[1] ||
		got[2].ParentID != ids[2] || got[3].ParentID != ids[3] || got[4].ParentID != ids[4] {
		t.Errorf("ids %+v, want %v", got, ids)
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
