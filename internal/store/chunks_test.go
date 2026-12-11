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

// readF32 reads a raw little-endian float32 file (the .f32 fixtures, in the form chunks.vec holds).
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
