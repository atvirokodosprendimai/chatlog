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
// A lock note is held here too: only the CLI's unlock removes one, never a caller that deletes what it judged stale.
// It writes nothing; a write still judges its dels again in its own transaction.
func (s *Store) KVDelHeld(ctx context.Context, project string, del []string) (map[string]string, error) {
	project, err := s.writeScope(ctx, project)
	if err != nil {
		return nil, err
	}
	held, err := s.delHeld(ctx, s.r, project, delWrite{del: del})
	if err != nil {
		return nil, err
	}
	for _, k := range del {
		col, stored := scoped(project, k)
		p, ok := strings.CutPrefix(stored, kvlock.Root+"/")
		if _, done := held[k]; done || !ok {
			continue
		}
		name := ""
		if col != "" {
			name = s.lockProject(ctx, col)
		}
		held[k] = fmt.Sprintf("del %q: a lock note; remove it with: %s", k, kvlock.Unlock(p, name))
	}
	return held, nil
}

// delWrite is what one write names that the held check reads: its dels, and the keys it sets or counts (each a live
// key once the write lands: a child of a deleted key, or a lock when it sets "append").
type delWrite struct {
	del  []string
	set  map[string]string
	incs []string
}

// checkDels is the held check of one write (inside its transaction, before any insert): one error naming every held
// key in key order, nil when none is.
func (s *Store) checkDels(ctx context.Context, q kvQuerier, project string, w delWrite) error {
	held, err := s.delHeld(ctx, q, project, w)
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
// lock (a global note lock/<p> = append covering the key's path, or the project's own one covering its key; live, or set
// by this same write) is held for the lock alone; else a key that heads live keys in its own scope after the write
// (stored ones it does not delete, and the ones it sets or counts) is held for them. It returns each held key, as the
// caller wrote it, with its fail text.
func (s *Store) delHeld(ctx context.Context, q kvQuerier, project string, w delWrite) (map[string]string, error) {
	held := map[string]string{}
	gone := map[string]bool{} // what the same write deletes, by colOf2
	for _, k := range w.del {
		gone[colOf2(project, k)] = true
	}
	adds := map[string]string{} // what the same write makes live, by colOf2: its value for a set, "" for a count
	for _, k := range w.incs {
		adds[colOf2(project, k)] = ""
	}
	for k, v := range w.set {
		adds[colOf2(project, k)] = v
	}
	for _, k := range w.del {
		if _, done := held[k]; done {
			continue
		}
		col, stored := scoped(project, k)
		why, err := s.lockOn(ctx, q, col, stored, adds)
		if err != nil {
			return nil, err
		}
		if why == "" {
			if why, err = liveChildren(ctx, q, col, stored, strings.HasPrefix(k, GlobalPrefix), gone, adds); err != nil {
				return nil, err
			}
		}
		if why != "" {
			held[k] = fmt.Sprintf("del %q: %s", k, why)
		}
	}
	return held, nil
}

// lockOn names the lock that covers stored key stored in column col, "" when none does: a global lock first, then (for
// a project key) the project's own; a lock is live, or set to "append" by the same write (adds, by colOf2). A lock note
// itself is never locked, and a project key is never one of the global notes (a bare project key "global" included).
func (s *Store) lockOn(ctx context.Context, q kvQuerier, col, stored string, adds map[string]string) (string, error) {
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
	on := func(lcol, c string) (bool, error) {
		if key, err := kvlock.Key(c, true); err == nil && adds[lcol+"\x00"+key] == kvlock.Value {
			return true, nil
		}
		return lockLive(ctx, q, lcol, c)
	}
	for _, c := range kvlock.Candidates(path) {
		if col != "" && (c == GlobalProject || strings.HasPrefix(c, GlobalPrefix)) {
			continue
		}
		hit, err := on("", c)
		if err != nil {
			return "", err
		}
		if hit {
			name, _ := kvlock.Key(c, false) // on saw c as a prefix Key takes
			return under(name, kvlock.Unlock(c, "")), nil
		}
	}
	if col == "" {
		return "", nil
	}
	for _, c := range kvlock.Candidates(stored) {
		hit, err := on(col, c)
		if err != nil {
			return "", err
		}
		if hit {
			lock, _ := kvlock.Key(c, true)
			return under(lock, kvlock.Unlock(c, s.lockProject(ctx, col))), nil
		}
	}
	return "", nil
}

// lockProject is a project as an unlock command names it: its first alias, else its short key. The alias is read on the
// read pool (WAL: never blocked by the write's own transaction); a failed read falls back to the short key.
func (s *Store) lockProject(ctx context.Context, col string) string {
	if al, err := s.Aliases(ctx, col); err == nil && len(al) > 0 {
		return al[0]
	}
	return shortKey(col)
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

// liveChildren names the live keys strictly under stored in column col after the write: the stored ones it does not
// delete (gone holds what it deletes) and the ones it sets or counts (adds, by colOf2); "" when none: up to 3, sorted,
// spelled with global/ when the deleted key was, then the count past 3.
// The key range (stored/ .. stored0, '0' being the byte after '/') lets the kv_key index serve it.
func liveChildren(ctx context.Context, q kvQuerier, col, stored string, global bool, gone map[string]bool, adds map[string]string) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT k.key FROM kv k WHERE k.key > ? AND k.key < ? AND k.project = ? AND k.deleted = 0
		AND k.rid = (SELECT max(rid) FROM kv m WHERE m.key = k.key AND m.project = k.project) ORDER BY k.key`, stored+"/", stored+"0", col)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return "", err
		}
		if !gone[col+"\x00"+c] {
			seen[c] = true
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	for a := range adds {
		if c, ok := strings.CutPrefix(a, col+"\x00"); ok && strings.HasPrefix(c, stored+"/") {
			seen[c] = true
		}
	}
	if len(seen) == 0 {
		return "", nil
	}
	left := slices.Sorted(maps.Keys(seen))
	if global {
		for i := range left {
			left[i] = GlobalPrefix + left[i]
		}
	}
	names := strings.Join(left[:min(3, len(left))], ", ")
	if len(left) > 3 {
		names += fmt.Sprintf(", ... (%d in all)", len(left))
	}
	return fmt.Sprintf("it heads %d live key(s) left after this write: %s; delete them in the same write or first, or keep it", len(left), names), nil
}
