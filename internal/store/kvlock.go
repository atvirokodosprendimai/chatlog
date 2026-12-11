// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/kvlock"
)

// ErrHeld marks a write refused because a del it names is held (docs/kv-lock.md): the key heads live keys the write
// leaves behind, or it lies under a lock. It always comes wrapped together with ErrRefused.
var ErrHeld = errors.New("held")

// kvQuerier is what the held check reads through: the write's own transaction, or the read pool for a caller that asks first.
type kvQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// KVDelHeld says, for a caller that must skip a key and not fail (the sweep), which of del a write into project would
// refuse now: each held key, as written, with the one text the refusal names it by; an empty map when none is held.
// It writes nothing; a write still judges its dels again in its own transaction.
func (s *Store) KVDelHeld(ctx context.Context, project string, del []string) (map[string]string, error) {
	project, err := s.writeScope(ctx, project)
	if err != nil {
		return nil, err
	}
	return s.delHeld(ctx, s.r, project, del)
}

// checkDels is the held check of one write (inside its transaction, before any insert): one error naming every held
// key in key order, nil when none is.
func (s *Store) checkDels(ctx context.Context, q kvQuerier, project string, del []string) error {
	held, err := s.delHeld(ctx, q, project, del)
	if err != nil || len(held) == 0 {
		return err
	}
	fails := make([]string, 0, len(held))
	for _, k := range slices.Sorted(maps.Keys(held)) {
		fails = append(fails, held[k])
	}
	return fmt.Errorf("%w: %w, nothing written: %s", ErrRefused, ErrHeld, strings.Join(fails, "; "))
}

// delHeld judges the dels of one write into a resolved project against both rules of docs/kv-lock.md: a key under a
// live lock (a global note lock/<p> = append covering the key's path, or the project's own one covering its key) is
// held for the lock alone; else a key that heads live keys in its own scope, other than those the same write deletes,
// is held for them. It returns each held key, as the caller wrote it, with its fail text.
func (s *Store) delHeld(ctx context.Context, q kvQuerier, project string, del []string) (map[string]string, error) {
	held := map[string]string{}
	gone := map[string]bool{} // what the same write deletes, by colOf2
	for _, k := range del {
		gone[colOf2(project, k)] = true
	}
	for _, k := range del {
		if _, done := held[k]; done {
			continue
		}
		col, stored := scoped(project, k)
		why, err := s.lockOn(ctx, q, col, stored)
		if err != nil {
			return nil, err
		}
		if why == "" {
			if why, err = liveChildren(ctx, q, col, stored, strings.HasPrefix(k, GlobalPrefix), gone); err != nil {
				return nil, err
			}
		}
		if why != "" {
			held[k] = fmt.Sprintf("del %q: %s", k, why)
		}
	}
	return held, nil
}

// lockOn names the live lock that covers stored key stored in column col, "" when none does: a global lock first,
// then (for a project key) the project's own. A lock note itself is never locked.
func (s *Store) lockOn(ctx context.Context, q kvQuerier, col, stored string) (string, error) {
	if strings.HasPrefix(stored, kvlock.Root+"/") {
		return "", nil
	}
	path := stored
	if col == "" {
		path = GlobalPrefix + stored
	}
	under := func(lock, unlock string) string {
		return fmt.Sprintf("under lock %q (append-only: set, inc and dec pass, del does not); remove the lock with: %s", lock, unlock)
	}
	for _, c := range kvlock.Candidates(path) {
		on, err := lockLive(ctx, q, "", c)
		if err != nil {
			return "", err
		}
		if on {
			name, _ := kvlock.Key(c, false) // lockLive saw c as a prefix Key takes
			return under(name, kvlock.Unlock(c, "")), nil
		}
	}
	if col == "" {
		return "", nil
	}
	for _, c := range kvlock.Candidates(stored) {
		on, err := lockLive(ctx, q, col, c)
		if err != nil {
			return "", err
		}
		if on {
			name := shortKey(col)
			if al, err := s.Aliases(ctx, col); err == nil && len(al) > 0 {
				name = al[0]
			}
			lock, _ := kvlock.Key(c, true)
			return under(lock, kvlock.Unlock(c, name)), nil
		}
	}
	return "", nil
}

// lockLive says whether the lock note of prefix c in column col (stored as lock/<c> in either: the global one drops its
// global/) is live with exactly kvlock.Value. A prefix kvlock.Key refuses (one under lock/) has no lock: it reads as none.
func lockLive(ctx context.Context, q kvQuerier, col, c string) (bool, error) {
	key, err := kvlock.Key(c, true)
	if err != nil {
		return false, nil
	}
	var v string
	var gone int
	err = q.QueryRowContext(ctx, `SELECT value, deleted FROM kv WHERE key = ? AND project = ? ORDER BY rid DESC LIMIT 1`, key, col).Scan(&v, &gone)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && gone == 0 && v == kvlock.Value, err
}

// liveChildren names the live keys strictly under stored in column col that the write leaves behind (gone holds what it
// deletes), "" when none: up to 3, sorted, spelled with global/ when the deleted key was, then the count past 3.
// The key range (stored/ .. stored0, '0' being the byte after '/') lets the kv_key index serve it.
func liveChildren(ctx context.Context, q kvQuerier, col, stored string, global bool, gone map[string]bool) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT k.key FROM kv k WHERE k.key > ? AND k.key < ? AND k.project = ? AND k.deleted = 0
		AND k.rid = (SELECT max(rid) FROM kv m WHERE m.key = k.key AND m.project = k.project) ORDER BY k.key`, stored+"/", stored+"0", col)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var left []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return "", err
		}
		if gone[col+"\x00"+c] {
			continue
		}
		if global {
			c = GlobalPrefix + c
		}
		left = append(left, c)
	}
	if err := rows.Err(); err != nil || len(left) == 0 {
		return "", err
	}
	names := strings.Join(left[:min(3, len(left))], ", ")
	if len(left) > 3 {
		names += fmt.Sprintf(", ... (%d in all)", len(left))
	}
	return fmt.Sprintf("it heads %d live key(s) left after this write: %s; delete them in the same write or first, or keep it", len(left), names), nil
}
