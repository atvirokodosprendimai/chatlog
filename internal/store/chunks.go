// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"encoding/binary"
	"math"
)

// The chunks table holds every embedding, one row per vector (docs/storage.md; internal/search/candidates_words.md says
// how a search reads it). Its DDL is chunksSchema, created by migrate.

// The kinds of chunk: the vector of an exchange, or of a kv row ("key: value"), by its parent's id.
const (
	ChunkExchange = "exchange"
	ChunkKV       = "kv"
)

// NearChunksIn asks for the K chunks of Kind nearest Query.
type NearChunksIn struct {
	Kind  string
	Query []float32
	K     int
}

// ChunkHit is one near chunk: its parent's id and the cosine of its vector to the query.
type ChunkHit struct {
	ParentID int64
	Score    float32
}

// NearChunks returns at most K chunks of Kind by cosine to Query, high to low, ties by the lower parent_id: an exact scan
// through vec1_cos_distance on the reader pool. A chunk of another length than Query is never a hit (vec1 would fail the
// statement on it). K <= 0 or an empty Query: no hits.
func (s *Store) NearChunks(ctx context.Context, in NearChunksIn) ([]ChunkHit, error) {
	if in.K <= 0 || len(in.Query) == 0 {
		return nil, nil
	}
	q := f32Blob(in.Query)
	rows, err := s.r.QueryContext(ctx, `SELECT parent_id, vec1_cos_distance(vec, ?) AS d FROM chunks
		WHERE kind = ? AND length(vec) = ? ORDER BY d, parent_id LIMIT ?`, q, in.Kind, len(q), in.K)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChunkHit
	for rows.Next() {
		var h ChunkHit
		var d float64
		if err := rows.Scan(&h.ParentID, &d); err != nil {
			return nil, err
		}
		h.Score = float32(1 - max(d, 0)) // a rounding d below 0 would give a cosine above 1
		out = append(out, h)
	}
	return out, rows.Err()
}

// HasChunks says whether chunks holds a vector of kind: a seek on chunks_kind_parent.
func (s *Store) HasChunks(ctx context.Context, kind string) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM chunks WHERE kind = ?)`, kind).Scan(&n)
	return n == 1, err
}

// CountChunks is how many vectors of kind chunks holds, on the reader pool: what a search weighs against the chromem
// index to choose its source.
func (s *Store) CountChunks(ctx context.Context, kind string) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM chunks WHERE kind = ?`, kind).Scan(&n)
	return n, err
}

// PutChunksIn is vectors of one kind to store, each under its parent's id.
type PutChunksIn struct {
	Kind   string
	Chunks []Chunk
}

// Chunk is one vector and the id of what it is the vector of.
type Chunk struct {
	ParentID int64
	Vec      []float32
}

// PutChunks stores each vector as raw little-endian float32 under (Kind, ParentID), replacing one there, in one
// transaction; a kind other than ChunkExchange or ChunkKV is refused.
func (s *Store) PutChunks(ctx context.Context, in PutChunksIn) error {
	if in.Kind != ChunkExchange && in.Kind != ChunkKV {
		return refuse("chunk kind %q: %s or %s", in.Kind, ChunkExchange, ChunkKV)
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range in.Chunks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, ?, ?)
			ON CONFLICT(kind, parent_id) DO UPDATE SET vec = excluded.vec`, c.ParentID, in.Kind, f32Blob(c.Vec)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// f32Blob is v as raw little-endian float32: the format of chunks.vec and of vec1's blobs on a little-endian machine.
func f32Blob(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}
