// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// The chunks table holds every embedding, one row per vector (docs/vectors.md, docs/storage.md;
// internal/search/candidates_words.md says how a search reads it). Its DDL is chunksSchema, created by migrate, and
// putChunks is the one function that writes its rows.

// The kinds of the chunks table: one collection of vectors each. A chunk's parent_id is an exchanges.id for
// ChunkExchange and a kv.rid for ChunkKV.
const (
	ChunkExchange = "exchange"
	ChunkKV       = "kv"
)

// Chunk is one vector of a parent row, as the blob vector.Encode makes (raw little-endian float32).
type Chunk struct {
	Parent int64
	Vec    []byte
}

// migratedKey is the meta row doctor --fix writes for a kind once every vector of its chromem directory is in chunks;
// its value is how many there were. Until it is there, a reader loads the chromem directory too.
func migratedKey(kind string) string { return "vectors_sqlite/" + kind }

// putChunks writes the chunks of one kind inside tx, the writer's. With replace a parent that has a row gets the new
// vector (a re-embedded exchange); without it the row there is kept (a copy that must not undo a newer vector). Refused,
// with nothing of tx committed by the caller: a kind other than ChunkExchange or ChunkKV; a parent given twice in one
// call (its two vectors could differ, and one would be dropped); a vector whose blob is not vector.BlobLen bytes
// (1024 float32), named by its kind and parent. It returns how many rows were inserted or changed.
func putChunks(ctx context.Context, tx *sql.Tx, kind string, items []Chunk, replace bool) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	if kind != ChunkExchange && kind != ChunkKV {
		return 0, fmt.Errorf("chunks kind %q: only %q and %q exist", kind, ChunkExchange, ChunkKV)
	}
	q := `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, ?, ?) ON CONFLICT(kind, parent_id) DO NOTHING`
	if replace {
		q = `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, ?, ?) ON CONFLICT(kind, parent_id) DO UPDATE SET vec = excluded.vec`
	}
	seen := make(map[int64]bool, len(items))
	var n int64
	for _, c := range items {
		if seen[c.Parent] {
			return 0, fmt.Errorf("vector of %s %d given twice in one write", kind, c.Parent)
		}
		seen[c.Parent] = true
		if len(c.Vec) != vector.BlobLen {
			return 0, fmt.Errorf("vector of %s %d: %d bytes, chatlog keeps %d (%d float32, bge-m3)", kind, c.Parent, len(c.Vec), vector.BlobLen, vector.Dim)
		}
		res, err := tx.ExecContext(ctx, q, c.Parent, kind, c.Vec)
		if err != nil {
			return 0, err
		}
		k, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		n += k
	}
	return n, nil
}

// deleteChunks removes the vectors of these parents of one kind inside tx; a parent without one is not an error.
func deleteChunks(ctx context.Context, tx *sql.Tx, kind string, parents []int64) error {
	for _, p := range parents {
		if _, err := tx.ExecContext(ctx, `DELETE FROM chunks WHERE kind = ? AND parent_id = ?`, kind, p); err != nil {
			return err
		}
	}
	return nil
}

// CopyIn is one batch of a copy into chunks: vectors of one kind that must be there afterwards, a row already there kept.
type CopyIn struct {
	Kind  string
	Items []Chunk
}

// CopyOut says what a batch did: Copied rows were new, Present of the batch's parents have a row now (copied or kept).
type CopyOut struct {
	Copied, Present int64
}

// CopyChunks writes one batch in one transaction with INSERT OR IGNORE semantics, then counts, in the same transaction,
// how many of the batch's parents have a row: a caller compares Present with the batch it gave, never a table total,
// so a row of another parent cannot stand in for a lost one.
func (s *Store) CopyChunks(ctx context.Context, in CopyIn) (CopyOut, error) {
	if len(in.Items) == 0 {
		return CopyOut{}, nil
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return CopyOut{}, err
	}
	defer tx.Rollback()
	var out CopyOut
	if out.Copied, err = putChunks(ctx, tx, in.Kind, in.Items, false); err != nil {
		return CopyOut{}, err
	}
	ids := make([]string, len(in.Items))
	for i, c := range in.Items {
		ids[i] = strconv.FormatInt(c.Parent, 10)
	}
	// the ids are integers formatted here, never caller text, so they go into the statement as a literal list
	q := `SELECT count(*) FROM chunks WHERE kind = ? AND parent_id IN (` + strings.Join(ids, ",") + `)`
	if err := tx.QueryRowContext(ctx, q, in.Kind).Scan(&out.Present); err != nil {
		return CopyOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return CopyOut{}, err // rolled back: nothing of the batch is there
	}
	return out, nil
}

// EachChunk calls f with every vector of a kind, by parent id ascending, from the reader pool: a reader beside the
// server sees the last committed rows. An error from f stops the walk and is returned.
func (s *Store) EachChunk(ctx context.Context, kind string, f func(parent int64, vec []byte) error) error {
	rows, err := s.r.QueryContext(ctx, `SELECT parent_id, vec FROM chunks WHERE kind = ? ORDER BY parent_id`, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p int64
		var v []byte
		if err := rows.Scan(&p, &v); err != nil {
			return err
		}
		if err := f(p, v); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ChunkCount is the number of vectors of a kind in the table.
func (s *Store) ChunkCount(ctx context.Context, kind string) (int64, error) {
	var n int64
	err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM chunks WHERE kind = ?`, kind).Scan(&n)
	return n, err
}

// VectorsMigrated says whether doctor --fix recorded the kind as copied, and how many chromem vectors it counted then.
func (s *Store) VectorsMigrated(ctx context.Context, kind string) (int64, bool, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, migratedKey(kind)).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("meta %s holds %q, not a count: %w", migratedKey(kind), v, err)
	}
	return n, true, nil
}

// SetVectorsMigrated records the kind as copied, with the number of chromem vectors the copy found all of in chunks.
func (s *Store) SetVectorsMigrated(ctx context.Context, kind string, n int64) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		migratedKey(kind), strconv.FormatInt(n, 10))
	return err
}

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
// through vec1_cos_distance on the reader pool. K <= 0 or an empty Query: no hits. A Query that is not vector.Dim floats
// is refused, naming its length (putChunks writes no chunk of another length, so no hits would be an empty success); the
// length test in the statement keeps any older row of another length away from vec1, which fails a statement on blobs
// of two lengths.
func (s *Store) NearChunks(ctx context.Context, in NearChunksIn) ([]ChunkHit, error) {
	if in.K <= 0 || len(in.Query) == 0 {
		return nil, nil
	}
	q, err := vector.Encode(in.Query)
	if err != nil {
		return nil, fmt.Errorf("near chunks of %s: %w", in.Kind, err)
	}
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

// ChunksCoverIn asks how far chunks covers Kind for vectors of Dim floats.
type ChunksCoverIn struct {
	Kind string
	Dim  int
}

// ChunksCoverOut is N, the chunks of Kind with Dim floats, and Missing: whether a vector chatlog recorded (a kv row in
// kv_vec, an exchange with an embedded_sha) has no chunk of Dim floats. Chunks of another length (another model) count
// for neither.
type ChunksCoverOut struct {
	N       int
	Missing bool
}

// ChunksCover measures, on the reader pool, what a search weighs before it reads chunks in place of the chromem index:
// two statements, each an index walk (chunks_kind_parent), no vector read.
func (s *Store) ChunksCover(ctx context.Context, in ChunksCoverIn) (ChunksCoverOut, error) {
	var out ChunksCoverOut
	size := 4 * in.Dim
	if err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM chunks WHERE kind = ? AND length(vec) = ?`, in.Kind, size).Scan(&out.N); err != nil {
		return out, err
	}
	recorded := `SELECT rid AS id FROM kv_vec`
	if in.Kind == ChunkExchange {
		recorded = `SELECT id FROM exchanges WHERE embedded_sha <> ''`
	}
	var missing int
	err := s.r.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM (`+recorded+`) AS r WHERE NOT EXISTS(
		SELECT 1 FROM chunks c WHERE c.kind = ? AND c.parent_id = r.id AND length(c.vec) = ?))`, in.Kind, size).Scan(&missing)
	out.Missing = missing == 1
	return out, err
}
