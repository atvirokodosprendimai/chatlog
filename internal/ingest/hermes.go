// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/atvirokodosprendimai/chatlog/internal/hermes"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// hermesBatch is how many Hermes message ids one read takes: short reads, so Hermes's checkpoints never wait on chatlog.
const hermesBatch = 2000

// hermesRead knows which Hermes files the last pass read whole: what /info tells the Hermes provider, which stops its
// own turn notes only for a file read. It owns its lock; each method is one short critical section with no I/O.
type hermesRead struct {
	mu sync.Mutex
	ok map[string]bool
}

func (h *hermesRead) set(path string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ok == nil {
		h.ok = map[string]bool{}
	}
	h.ok[path] = ok
}

func (h *hermesRead) list() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for p, ok := range h.ok {
		if ok {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// HermesRead lists the Hermes files whose last pass read them to the end, absolute; one not read yet or failing is absent.
func (in *Ingester) HermesRead() []string { return in.hermesRead.list() }

// HermesDBs lists the state.db files of the Hermes homes in Ingester.Hermes, each profile's project with the suffix of
// the agent_suffix role, read now (a caller that only counts them has no pass of its own).
func (in *Ingester) HermesDBs() []hermes.DB {
	return in.hermesDBs(in.roles(context.Background()))
}

// hermesDBs is HermesDBs with the roles of the pass.
func (in *Ingester) hermesDBs(roles system.Roles) []hermes.DB {
	var out []hermes.DB
	seen := map[string]bool{}
	suffix := roles.Word("agent_suffix")
	for _, h := range in.Hermes {
		for _, db := range hermes.Find(hermes.FindIn{Home: h, Suffix: suffix}) {
			if !seen[db.Path] {
				seen[db.Path] = true
				out = append(out, db)
			}
		}
	}
	return out
}

// HermesScan reads what every Hermes state.db gained. A file Hermes holds locked past the busy timeout is skipped and
// its error returned with the others: its cursor did not move, so the next pass reads it from where it was.
func (in *Ingester) HermesScan(ctx context.Context) error {
	return in.hermesScan(ctx, in.roles(ctx))
}

// hermesScan is HermesScan with the roles of the pass.
func (in *Ingester) hermesScan(ctx context.Context, roles system.Roles) error {
	var errs []error
	for _, db := range in.hermesDBs(roles) {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := in.HermesDB(ctx, db)
		in.hermesRead.set(db.Path, err == nil)
		if err != nil {
			errs = append(errs, fmt.Errorf("hermes %s: %w (skipped, retried next pass)", db.Path, err))
		}
	}
	return errors.Join(errs...)
}

// HermesCursor is the key of a Hermes file's cursor in the cursors table; a session's is it + "#" + the session id.
func HermesCursor(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return hermes.SourcePrefix + path
}

// HermesDB reads one file batch by batch until a batch comes back short. Each session's rows commit with its cursor;
// the file's cursor moves after every session of the batch is in, so a kill in between re-reads, never loses.
func (in *Ingester) HermesDB(ctx context.Context, db hermes.DB) error {
	r, err := hermes.Open(hermes.OpenIn{Path: db.Path, Busy: in.HermesBusy})
	if err != nil {
		return err
	}
	defer r.Close()
	key := HermesCursor(db.Path)
	batch := in.HermesBatch
	if batch <= 0 {
		batch = hermesBatch
	}
	for {
		cur, err := in.Store.CursorOf(ctx, key)
		if err != nil {
			return err
		}
		ch, err := r.Changes(ctx, hermes.ChangesIn{After: cur.ReadTo, Max: batch})
		if err != nil || ch.Hi == 0 {
			return err
		}
		for _, sid := range ch.Sessions {
			if err := in.hermesSession(ctx, r, db, key, sid, ch.Hi); err != nil {
				return fmt.Errorf("session %s: %w", sid, err)
			}
		}
		if err := in.Store.Apply(ctx, key, nil, store.Cursor{Offset: ch.Hi, ReadTo: ch.Hi}); err != nil {
			return err
		}
		if ch.Count < batch {
			return nil
		}
	}
}

// hermesSession reads one session from its cursor up to hi and commits its exchanges with the cursor.
func (in *Ingester) hermesSession(ctx context.Context, r *hermes.Reader, db hermes.DB, key, sid string, hi int64) error {
	skey := key + "#" + sid
	sc, err := in.Store.CursorOf(ctx, skey)
	if err != nil {
		return err
	}
	sess, err := r.Session(ctx, sid)
	if err != nil {
		return err
	}
	msgs, err := r.Messages(ctx, hermes.MessagesIn{Session: sid, From: sc.Offset, To: hi})
	if err != nil {
		return err
	}
	out := hermes.Build(hermes.BuildIn{Source: skey, Session: sess, From: sc.Offset, Messages: msgs})
	var rows []store.Row
	keep := func(e transcript.Exchange) {
		if in.Since.IsZero() || e.Time.IsZero() || !e.Time.Before(in.Since) {
			row := in.ToRow(e)
			if e.Cwd == "" { // no directory to name a repository: the profile's project, where its notes are
				row.Project, row.PKey = db.Project, ""
			}
			rows = append(rows, row)
		}
	}
	for _, e := range out.Closed {
		keep(e)
	}
	if out.Open != nil {
		keep(*out.Open)
	}
	return in.Store.Apply(ctx, skey, rows, store.Cursor{Offset: out.Next, ReadTo: hi})
}
