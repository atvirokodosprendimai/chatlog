// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"testing"
	"time"
)

// Forget deletes a forgotten exchange's vector in the same transaction; a kv vector of the same parent number stays.
func TestForgetRemovesChunk(t *testing.T) {
	ctx, s := context.Background(), open(t)
	put(t, s, "p", 1, "one")
	pend, err := s.PendingEmbeds(ctx, 10, time.Time{})
	if err != nil || len(pend) != 1 {
		t.Fatalf("pending %v %v", pend, err)
	}
	id := pend[0].ID
	vec := []byte{0, 0, 128, 63} // 1.0 as one little-endian float32
	for _, kind := range []string{ChunkExchange, ChunkKV} {
		if _, err := s.CopyChunks(ctx, CopyIn{Kind: kind, Items: []Chunk{{Parent: id, Vec: vec}}}); err != nil {
			t.Fatal(err)
		}
	}
	ids, _, err := s.Forget(ctx, "s", time.Time{})
	if err != nil || len(ids) != 1 || ids[0] != id {
		t.Fatalf("forget: %v %v", ids, err)
	}
	if n, err := s.ChunkCount(ctx, ChunkExchange); err != nil || n != 0 {
		t.Fatalf("exchange chunks after forget: %d %v", n, err)
	}
	if n, err := s.ChunkCount(ctx, ChunkKV); err != nil || n != 1 {
		t.Fatalf("kv chunks after forget: %d %v", n, err)
	}
}
