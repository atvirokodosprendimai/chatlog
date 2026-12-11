// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

var (
	vecOne = blob(1) // 1024 float32, the first 1.0
	vecTwo = blob(2)
)

// blob is a stored vector: 1024 little-endian float32, the first one first, the rest zero.
func blob(first float32) []byte {
	b := make([]byte, 4096)
	binary.LittleEndian.PutUint32(b, math.Float32bits(first))
	return b
}

// pendingOf inserts one exchange per text and returns them as PendingEmbeds gives them.
func pendingOf(t *testing.T, s *Store, texts ...string) []Pending {
	t.Helper()
	for i, text := range texts {
		put(t, s, "p", i+1, text)
	}
	pend, err := s.PendingEmbeds(context.Background(), 10, time.Time{})
	if err != nil || len(pend) != len(texts) {
		t.Fatalf("pending %v %v", pend, err)
	}
	return pend
}

// chunksOf maps each parent of a kind to its vector blob.
func chunksOf(t *testing.T, s *Store, kind string) map[int64][]byte {
	t.Helper()
	out := map[int64][]byte{}
	if err := s.EachChunk(context.Background(), kind, func(parent int64, vec []byte) error {
		out[parent] = vec
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// An item without a vector is refused, naming it, and nothing of its batch is written: no chunk, no embedded mark.
func TestMarkEmbeddedRefusesAnItemWithoutAVector(t *testing.T) {
	ctx, s := context.Background(), open(t)
	pend := pendingOf(t, s, "one", "two")
	pend[0].Vec = vecOne
	_, err := s.MarkEmbedded(ctx, pend)
	want := fmt.Sprintf("exchange %d: marked embedded without a vector", pend[1].ID)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err %v, want %q", err, want)
	}
	if c := chunksOf(t, s, ChunkExchange); len(c) != 0 {
		t.Fatalf("chunks after a refused batch: %v", c)
	}
	if p, err := s.PendingEmbeds(ctx, 10, time.Time{}); err != nil || len(p) != 2 {
		t.Fatalf("pending after a refused batch: %v %v", p, err)
	}
}

// An exchange whose text changed while its vector was made stays pending and keeps the vector it had.
func TestMarkEmbeddedSkipsTheChunkOfAChangedExchange(t *testing.T) {
	ctx, s := context.Background(), open(t)
	pend := pendingOf(t, s, "one")
	pend[0].Vec = vecOne
	if _, err := s.MarkEmbedded(ctx, pend); err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.ExecContext(ctx, `UPDATE exchanges SET sha='one, grown' WHERE id=?`, pend[0].ID); err != nil {
		t.Fatal(err)
	}
	pend[0].Vec = vecTwo // made from the old text
	if marked, err := s.MarkEmbedded(ctx, pend); err != nil || len(marked) != 0 {
		t.Fatalf("marked %v %v: want none, the text changed", marked, err)
	}
	if c := chunksOf(t, s, ChunkExchange); len(c) != 1 || !bytes.Equal(c[pend[0].ID], vecOne) {
		t.Fatalf("chunks %v: want the earlier vector kept", c)
	}
	if p, err := s.PendingEmbeds(ctx, 10, time.Time{}); err != nil || len(p) != 1 {
		t.Fatalf("pending after a changed text: %v %v", p, err)
	}
}

// An exchange deleted while its vector was made gets no chunk: it would be an orphan.
func TestMarkEmbeddedSkipsTheChunkOfADeletedExchange(t *testing.T) {
	ctx, s := context.Background(), open(t)
	pend := pendingOf(t, s, "one")
	if _, err := s.w.ExecContext(ctx, `DELETE FROM exchanges WHERE id=?`, pend[0].ID); err != nil {
		t.Fatal(err)
	}
	pend[0].Vec = vecOne
	if _, err := s.MarkEmbedded(ctx, pend); err != nil {
		t.Fatal(err)
	}
	if c := chunksOf(t, s, ChunkExchange); len(c) != 0 {
		t.Fatalf("chunks of a deleted exchange: %v", c)
	}
}

// A note without a vector is refused, naming it; it stays pending and gets no chunk.
func TestKVMarkEmbeddedRefusesAnItemWithoutAVector(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"fact/a": "A"}, nil); err != nil {
		t.Fatal(err)
	}
	pend, err := s.KVPending(ctx, 10)
	if err != nil || len(pend) != 1 {
		t.Fatalf("pending %v %v", pend, err)
	}
	err = s.KVMarkEmbedded(ctx, pend)
	want := fmt.Sprintf("kv %d: marked embedded without a vector", pend[0].ID)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err %v, want %q", err, want)
	}
	if c := chunksOf(t, s, ChunkKV); len(c) != 0 {
		t.Fatalf("chunks after a refused batch: %v", c)
	}
	if p, err := s.KVPending(ctx, 10); err != nil || len(p) != 1 {
		t.Fatalf("pending after a refused batch: %v %v", p, err)
	}
}
