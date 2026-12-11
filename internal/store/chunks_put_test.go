// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// padBlob is xs zero-padded to vector.Dim floats, as the blob the store keeps: the cosine of two padded vectors is that of
// the short ones.
func padBlob(t *testing.T, xs ...float32) []byte {
	t.Helper()
	v := make([]float32, vector.Dim)
	copy(v, xs)
	b, err := vector.Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// HasChunks sees a kind once it has a vector; a chunk of another length (a row the writer refuses, put in by hand as an
// older file could hold it) is never a hit and does not fail the search (vec1_cos_distance raises an error on blobs of
// two lengths, so the statement must keep such a row away from it); a query of another length has no hits.
func TestHasChunksAndARowOfAnotherLength(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if has, err := s.HasChunks(ctx, ChunkKV); err != nil || has {
		t.Fatalf("empty: %v %v", has, err)
	}
	if _, err := s.CopyChunks(ctx, CopyIn{Kind: ChunkKV, Items: []Chunk{{1, padBlob(t, 1, 0)}, {2, padBlob(t, 1, 1)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.ExecContext(ctx, `INSERT INTO chunks(parent_id, kind, vec) VALUES(3, ?, ?)`, ChunkKV, make([]byte, 12)); err != nil {
		t.Fatal(err)
	}
	if has, err := s.HasChunks(ctx, ChunkKV); err != nil || !has {
		t.Fatalf("kv: %v %v", has, err)
	}
	if has, err := s.HasChunks(ctx, ChunkExchange); err != nil || has {
		t.Fatalf("exchange: %v %v", has, err)
	}
	q := make([]float32, vector.Dim)
	q[0] = 2
	got, err := s.NearChunks(ctx, NearChunksIn{Kind: ChunkKV, Query: q, K: 10})
	if err != nil || len(got) != 2 || got[0].ParentID != 1 || got[1].ParentID != 2 || got[0].Score < 0.9999 || got[1].Score > 0.7072 || got[1].Score < 0.7070 {
		t.Fatalf("1 at cosine 1, then 2 at 0.7071; 3 of another length left out: %+v %v", got, err)
	}
	// a query of another length is refused, naming it: no hits would read as an empty success to a caller that chose
	// chunks (with no chromem index open, any chunk covers the kind)
	if got, err := s.NearChunks(ctx, NearChunksIn{Kind: ChunkKV, Query: []float32{2, 0, 0}, K: 10}); err == nil || !strings.Contains(err.Error(), "3 floats") || len(got) != 0 {
		t.Fatalf("a query of 3 floats: %+v %v, want refused, naming its length", got, err)
	}
	if got, err := s.NearChunks(ctx, NearChunksIn{Kind: ChunkKV, K: 10}); err != nil || len(got) != 0 {
		t.Fatalf("an empty query: %+v %v, want no hits", got, err)
	}
}

// Chunks outlive a restart: after Close and Open of the same file HasChunks is true and NearChunks answers the same.
func TestChunksOutliveARestart(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "c.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CopyChunks(ctx, CopyIn{Kind: ChunkKV, Items: []Chunk{{7, padBlob(t, 1, 0)}, {9, padBlob(t, 1, 1)}}}); err != nil {
		t.Fatal(err)
	}
	q := make([]float32, vector.Dim)
	q[0] = 1
	in := NearChunksIn{Kind: ChunkKV, Query: q, K: 5}
	before, err := s.NearChunks(ctx, in)
	if err != nil || len(before) != 2 {
		t.Fatalf("before: %+v %v", before, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if has, err := s.HasChunks(ctx, ChunkKV); err != nil || !has {
		t.Fatalf("after a restart: %v %v", has, err)
	}
	after, err := s.NearChunks(ctx, in)
	if err != nil || len(after) != len(before) || after[0] != before[0] || after[1] != before[1] {
		t.Fatalf("after a restart %+v, before %+v (%v)", after, before, err)
	}
}
