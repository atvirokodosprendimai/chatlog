// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"errors"
)

// SessionBornIn names the session whose start is asked.
type SessionBornIn struct{ Session string }

// SessionBornOut is the source the session began with: the input of its earliest SessionStart row (startup, resume,
// clear or compact), "" when the hooks recorded no such row.
type SessionBornOut struct{ Source string }

// SessionBorn reads how a session began, from the events its hooks recorded.
func (s *Store) SessionBorn(ctx context.Context, in SessionBornIn) (SessionBornOut, error) {
	var source string
	err := s.r.QueryRowContext(ctx, `SELECT input FROM events WHERE session=? AND event='SessionStart' ORDER BY id LIMIT 1`, in.Session).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return SessionBornOut{}, nil
	}
	return SessionBornOut{Source: source}, err
}
