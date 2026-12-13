// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// A link delete is a tombstone row, and a tombstone over an edge that was not live ends nothing. So a delete counts only
// the edges that were live in the scope it resolved, writes nothing for the others, and names them.

// LinkDelProbe is one requested delete with what the store saw before the call: Here, a live edge (s, p, o) in the scope
// the call resolves; Global, one in the global notes, read only when that scope is a project's.
type LinkDelProbe struct {
	Link         Link
	Here, Global bool
}

// LinkDelIn is the deletes of one call, in the order asked.
type LinkDelIn struct {
	Probes []LinkDelProbe
}

// KVLinkMiss is a requested delete that ended no edge. HeldIn is "global" when the same edge is live in the global notes
// while the call was in a project's scope (a delete there cannot end it: call in the global scope), else empty.
type KVLinkMiss struct {
	Link
	HeldIn string `json:"held_in,omitempty"`
}

// LinkDelOut says which probes to write a tombstone for (Ended, by index into Probes) and which found nothing to end.
// A repeat of an edge asked earlier in the same call is dropped: it ends nothing a second time.
type LinkDelOut struct {
	Ended    []int
	NotFound []KVLinkMiss
}

// decideLinkDel is the one decision of a delete: live here, ended; else not found, naming the global notes when they hold it.
// The decision is the domain's (KvLinkDel); this maps the probes to it and the answer back.
func decideLinkDel(in LinkDelIn) LinkDelOut {
	probes := make([]domain.KvLinkDelProbe, len(in.Probes))
	for i, p := range in.Probes {
		probes[i] = domain.KvLinkDelProbe{Link: domain.KvLink(p.Link), Here: p.Here, Global: p.Global}
	}
	o := domain.KvLinkDel(domain.KvLinkDelIn{Probes: probes})
	out := LinkDelOut{Ended: o.Ended}
	for _, m := range o.NotFound {
		out.NotFound = append(out.NotFound, KVLinkMiss{Link: Link(m.Link), HeldIn: m.HeldIn})
	}
	return out
}

// liveLinkRow says whether the edge l (its subject as stored, o_project resolved) has a live last row in the scope col.
func liveLinkRow(ctx context.Context, tx *sql.Tx, col string, l Link) (bool, error) {
	var deleted int
	switch err := tx.QueryRowContext(ctx, `SELECT deleted FROM kv_link WHERE s = ? AND p = ? AND o = ? AND o_project = ? AND project = ? ORDER BY rid DESC LIMIT 1`,
		l.S, l.P, l.O, l.OProject, col).Scan(&deleted); {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	}
	return deleted == 0, nil
}
