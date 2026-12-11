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
)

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

// kindLen is the byte length of the kind's vectors in the table, 0 when it holds none yet: the first vector of a kind
// fixes the length of all of them, so one model's vectors are never mixed with another's.
func kindLen(ctx context.Context, tx *sql.Tx, kind string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT length(vec) FROM chunks WHERE kind = ? LIMIT 1`, kind).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// putChunks writes the chunks of one kind inside tx, the writer's. With replace a parent that has a row gets the new
// vector (a re-embedded exchange); without it the row there is kept (a copy that must not undo a newer vector). Refused,
// with nothing of tx committed by the caller: a kind other than ChunkExchange or ChunkKV; a parent given twice in one
// call (its two vectors could differ, and one would be dropped); a vector that is empty, not a whole number of floats,
// or of another length than the kind's, named by its parent. It returns how many rows were inserted or changed.
func putChunks(ctx context.Context, tx *sql.Tx, kind string, items []Chunk, replace bool) (int64, error) {
	if len(items) == 0 {
		return 0, nil
	}
	if kind != ChunkExchange && kind != ChunkKV {
		return 0, fmt.Errorf("chunks kind %q: only %q and %q exist", kind, ChunkExchange, ChunkKV)
	}
	want, err := kindLen(ctx, tx, kind)
	if err != nil {
		return 0, err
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
		if len(c.Vec) == 0 || len(c.Vec)%4 != 0 {
			return 0, fmt.Errorf("vector of %s %d: %d bytes, not a whole, non-empty number of 4-byte floats", kind, c.Parent, len(c.Vec))
		}
		if want == 0 {
			want = len(c.Vec)
		}
		if len(c.Vec) != want {
			return 0, fmt.Errorf("vector of %s %d: %d floats, the %s vectors in the table have %d (one embedding model per kind)", kind, c.Parent, len(c.Vec)/4, kind, want/4)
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
