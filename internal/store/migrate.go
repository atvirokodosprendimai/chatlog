// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"fmt"
)

// columns added after the first release: what an older file lacks. A row from before has the default: no project key on
// an exchange (it is matched by its name), the global scope on a note and on a link (it is seen by every project, as it
// was), no author on a link (by unknown), no project named for a link's object (it is read in the reader's scope, as it
// was), and not archived on an exchange. Nothing is rewritten, so an older version of
// the file's rows read the same; an older binary names its columns, so it writes and reads beside the new ones.
var addedColumns = []struct{ table, col, ddl string }{
	{"exchanges", "pkey", "TEXT NOT NULL DEFAULT ''"},
	{"kv", "expires", "TEXT NOT NULL DEFAULT ''"},
	{"kv", "body", "TEXT NOT NULL DEFAULT ''"},
	{"kv", "project", "TEXT NOT NULL DEFAULT ''"},
	{"kv_link", "project", "TEXT NOT NULL DEFAULT ''"},
	{"kv_link", "stated_by", "TEXT NOT NULL DEFAULT ''"},
	{"kv_link", "o_project", "TEXT NOT NULL DEFAULT ''"},
	{"exchanges", "archived", "INTEGER NOT NULL DEFAULT 0"},
}

// chunksSchema is the table of every embedding (chunks.go, docs/storage.md), added the additive way: created by migrate
// when missing, in its transaction; an older binary never names it.
const chunksSchema = `CREATE TABLE IF NOT EXISTS chunks(id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL, kind TEXT NOT NULL, vec BLOB NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS chunks_kind_parent ON chunks(kind, parent_id);`

// querier is a pool or a transaction: what migrate looks at the schema through.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// chunksMissing says whether the chunks table or its index is not in the file.
func chunksMissing(ctx context.Context, q querier) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name IN ('chunks', 'chunks_kind_parent')`).Scan(&n)
	return n != 2, err
}

// columnMissing says whether table has no column col.
func columnMissing(ctx context.Context, q querier, table, col string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, col).Scan(&n)
	return n == 0, err
}

// migrate brings a file written by an older version up to the schema: the chunks table and each missing column are
// added in one IMMEDIATE transaction, so an interrupted run leaves the file as it was and a repeat does nothing. A file
// with nothing missing is only read: it never asks for the write lock.
func migrate(db *sql.DB) error {
	ctx := context.Background()
	// Looked at without the write lock: a file that is up to date (nearly every open) must not wait for it, or a hook
	// that gives the lock a second would lose its event whenever the server is writing.
	missing, err := chunksMissing(ctx, db)
	if err != nil {
		return err
	}
	for _, c := range addedColumns {
		m, err := columnMissing(ctx, db, c.table, c.col)
		if err != nil {
			return err
		}
		missing = missing || m
	}
	if !missing {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil) // the writer pool begins IMMEDIATE: two processes migrating take turns; each part is looked at again under the lock
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if m, err := chunksMissing(ctx, tx); err != nil {
		return err
	} else if m {
		if _, err := tx.ExecContext(ctx, chunksSchema); err != nil {
			return fmt.Errorf("chunks: %w", err)
		}
	}
	for _, c := range addedColumns {
		m, err := columnMissing(ctx, tx, c.table, c.col)
		if err != nil {
			return err
		}
		if m {
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, c.table, c.col, c.ddl)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
