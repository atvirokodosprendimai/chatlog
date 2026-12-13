// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"strings"
)

// A note is found by its words as well as by meaning: kv_fts indexes every row's key and head (the set value; a body is
// not indexed, as for the vectors), so a lookup answers in milliseconds with no embedder. chatlog only inserts kv rows,
// so the insert trigger keeps the index (the delete trigger is for a row removed by hand); an older chatlog writing the
// same file fires the same triggers, they live in the file.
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

// KVFind finds notes by words in the full-text index of kv. The match, the scope, the prefix and "still its key's last
// value" are one statement, ranked by bm25 and cut at Limit, so a word in thousands of old values or of other projects'
// notes costs one pass over the matches, never a pass over the table per batch (measured 20 s at 60k notes before).
// The rows found are then read as KVLatestWith reads them, so a hit looks like a hit by meaning.
func (s *Store) KVFind(ctx context.Context, in KVFindIn) ([]KVFound, error) {
	terms := Terms(in.Query)
	if len(terms) == 0 {
		return []KVFound{}, nil
	}
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	uses, err := s.usesCols(ctx, project)
	if err != nil {
		return nil, err
	}
	scope, sargs, prefix := kvScope(project, in.Prefix)
	scope, sargs = usesScope(scope, sargs, in.Prefix, uses)
	later := `n.rid > k.rid` // a later row of the key, a delete included: this one is not its last value
	if in.WithDeleted {
		later += ` AND n.deleted = 0` // with deleted: the last value written, though a delete came after it
	}
	// the limit goes to the project's own and global notes first, the used projects' fill what is left: a used project
	// that matches better never pushes the project's own note out
	order := `bm25(kv_fts, 1.0, 2.0), kv_fts.rowid DESC`
	args := append(append([]any{ftsMatch(terms, "")}, sargs...), prefix)
	if len(uses) > 0 {
		order = `k.project IN (` + strings.TrimSuffix(strings.Repeat("?,", len(uses)), ",") + `), ` + order
		for _, u := range uses {
			args = append(args, u.col) // the column, never the struct: SQL binds strings
		}
	}
	rows, err := s.r.QueryContext(ctx, `SELECT kv_fts.rowid, -bm25(kv_fts, 1.0, 2.0) FROM kv_fts JOIN kv k ON k.rid = kv_fts.rowid
		WHERE kv_fts MATCH ? AND `+scope+` AND instr(k.key, ?) = 1 AND k.deleted = 0
		AND NOT EXISTS (SELECT 1 FROM kv n WHERE n.key = k.key AND n.project = k.project AND `+later+`)
		ORDER BY `+order+` LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	var rids []int64
	score := map[int64]float64{}
	for rows.Next() {
		var rid int64
		var sc float64
		if err := rows.Scan(&rid, &sc); err != nil {
			rows.Close()
			return nil, err
		}
		rids, score[rid] = append(rids, rid), sc
	}
	rows.Close() // closed before the second read: a cursor held while another connection is taken can starve the pool
	if err := rows.Err(); err != nil {
		return nil, err
	}
	roles, err := s.Roles(ctx)
	if err != nil {
		return nil, err
	}
	live, err := s.kvLatestAll(ctx, project, uses, rids, in.Prefix, in.WithDeleted, roles)
	if err != nil {
		return nil, err
	}
	out := []KVFound{}
	for _, rid := range rids {
		if e, ok := live[rid]; ok {
			out = append(out, KVFound{KV: e, Score: score[rid]})
		}
	}
	return out, nil
}
