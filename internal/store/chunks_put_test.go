// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"testing"
)

// PutChunks writes and replaces by (kind, parent_id) and refuses an unknown kind; HasChunks sees a kind once it has a
// vector; a chunk of another length than the query is never a hit and does not fail the search (vec1_cos_distance
// raises an error on blobs of two lengths, so the SQL must keep such a row away from it).
func TestPutChunksHasChunksAndARowOfAnotherLength(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if has, err := s.HasChunks(ctx, ChunkKV); err != nil || has {
		t.Fatalf("empty: %v %v", has, err)
	}
	if err := s.PutChunks(ctx, PutChunksIn{Kind: "note", Chunks: []Chunk{{ParentID: 1, Vec: []float32{1}}}}); !errors.Is(err, ErrRefused) {
		t.Fatalf("kind note: %v", err)
	}
	if err := s.PutChunks(ctx, PutChunksIn{Kind: ChunkKV, Chunks: []Chunk{
		{ParentID: 1, Vec: []float32{0, 1}}, {ParentID: 2, Vec: []float32{1, 1}}, {ParentID: 3, Vec: []float32{1, 0, 0}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutChunks(ctx, PutChunksIn{Kind: ChunkKV, Chunks: []Chunk{{ParentID: 1, Vec: []float32{1, 0}}}}); err != nil {
		t.Fatal(err)
	}
	if has, err := s.HasChunks(ctx, ChunkKV); err != nil || !has {
		t.Fatalf("kv: %v %v", has, err)
	}
	if has, err := s.HasChunks(ctx, ChunkExchange); err != nil || has {
		t.Fatalf("exchange: %v %v", has, err)
	}
	got, err := s.NearChunks(ctx, NearChunksIn{Kind: ChunkKV, Query: []float32{2, 0}, K: 10})
	if err != nil || len(got) != 2 || got[0].ParentID != 1 || got[1].ParentID != 2 || got[0].Score < 0.9999 || got[1].Score > 0.7072 || got[1].Score < 0.7070 {
		t.Fatalf("1 replaced by (1, 0) at cosine 1, then 2 at 0.7071; 3 of another length left out: %+v %v", got, err)
	}
}
