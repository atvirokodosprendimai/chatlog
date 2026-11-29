// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
)

// A note is found by its words as well as by meaning: kv_fts indexes every row's key and head (the set value; a body is
// not indexed, as for the vectors), so a lookup answers in milliseconds with no embedder. kv rows are only ever inserted,
// so the insert trigger keeps the index; an older chatlog writing the same file fires the same trigger, it lives in the file.
const kvFTSSchema = `
CREATE VIRTUAL TABLE kv_fts USING fts5(key, value, content='kv', content_rowid='rid', tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER kv_fts_ai AFTER INSERT ON kv BEGIN INSERT INTO kv_fts(rowid, key, value) VALUES (new.rid, new.key, new.value); END;
CREATE TRIGGER kv_fts_ad AFTER DELETE ON kv BEGIN INSERT INTO kv_fts(kv_fts, rowid, key, value) VALUES ('delete', old.rid, old.key, old.value); END;
INSERT INTO kv_fts(kv_fts) VALUES ('rebuild');`

// kvFTS creates kv_fts and indexes the notes already written, once: a file that has it is looked at without the write
// lock, as migrate does, and two processes creating it take turns under the lock.
func kvFTS(db *sql.DB) error {
	ctx := context.Background()
	has := func(q interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}) (bool, error) {
		var n int
		err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'kv_fts'`).Scan(&n)
		return n > 0, err
	}
	if ok, err := has(db); ok || err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if ok, err := has(tx); ok || err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, kvFTSSchema); err != nil {
		return err
	}
	return tx.Commit()
}

// KVFindIn is a lookup of notes by their words: Query's words, any of them (OR), each key at its last value in the scope
// of Project, under Prefix; at most Limit (default 10). WithDeleted also finds a deleted key, at the value it had.
type KVFindIn struct {
	Project     string
	Query       string
	Prefix      string
	Limit       int
	WithDeleted bool
}

// KVFound is one note found, with its rank: bm25 negated, larger is better, comparable within one answer only.
type KVFound struct {
	KV
	Score float64
}

// KVFind finds notes by words in the full-text index of kv. It ranks in the index alone, then keeps, batch by batch in
// rank order, the rows that are still their key's last value in scope: an old value of a key matches too, and is passed over.
func (s *Store) KVFind(ctx context.Context, in KVFindIn) ([]KVFound, error) {
	terms := Terms(in.Query)
	if len(terms) == 0 {
		return []KVFound{}, nil
	}
	if _, err := s.ResolveProject(ctx, in.Project); err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	type ranked struct {
		rid   int64
		score float64
	}
	var all []ranked
	err := func() error { // read whole before a row is looked at: see FTS
		rows, err := s.r.QueryContext(ctx, `SELECT rowid, -bm25(kv_fts, 1.0, 2.0) FROM kv_fts WHERE kv_fts MATCH ?
			ORDER BY bm25(kv_fts, 1.0, 2.0), rowid DESC`, ftsMatch(terms, ""))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r ranked
			if err := rows.Scan(&r.rid, &r.score); err != nil {
				return err
			}
			all = append(all, r)
		}
		return rows.Err()
	}()
	if err != nil {
		return nil, err
	}
	out := []KVFound{}
	seen := map[string]bool{} // one hit per key and project: two rows of one key are never both its last
	size := max(4*limit, 64)
	for len(all) > 0 && len(out) < limit {
		batch := all[:min(size, len(all))]
		all = all[len(batch):]
		rids := make([]int64, len(batch))
		for i, r := range batch {
			rids[i] = r.rid
		}
		live, err := s.KVLatestWith(ctx, in.Project, rids, in.Prefix, in.WithDeleted)
		if err != nil {
			return nil, err
		}
		for _, r := range batch {
			e, ok := live[r.rid]
			id := e.Project + "\x00" + e.Key
			if ok && !seen[id] && len(out) < limit {
				seen[id] = true
				out = append(out, KVFound{KV: e, Score: r.score})
			}
		}
		size = min(2*size, 500*16)
	}
	return out, nil
}
