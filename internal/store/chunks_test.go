// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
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
