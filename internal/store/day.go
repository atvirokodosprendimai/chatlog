// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// WindowIn names a span of time, [Since, Until), and the project whose exchanges are read: a name, alias or key, or every
// project when it is empty or "*". Each is called with every exchange in it, its whole text included.
type WindowIn struct {
	Since, Until time.Time
	Project      string
	Each         func(Row) error
}

// WindowOut says how many exchanges Each was called with.
type WindowOut struct {
	Rows int
}

// Window reads the exchanges of a span of time oldest first, as Export reads those of a session.
func (s *Store) Window(ctx context.Context, in WindowIn) (WindowOut, error) {
	var out WindowOut
	if in.Each == nil {
		return out, errors.New("window: no function to call with the rows")
	}
	w := domain.DayWindow(domain.DayWindowIn{Since: in.Since, Until: in.Until})
	cond, args := `e.time >= ? AND e.time < ?`, []any{w.From, w.To}
	if in.Project != "" && in.Project != AllProjects {
		c, a, err := s.projectCond(ctx, in.Project)
		if err != nil {
			return out, err
		}
		cond, args = cond+` AND `+c, append(args, a...)
	}
	rows, err := s.r.QueryContext(ctx, `SELECT `+rowCols+`, e.text FROM exchanges e WHERE `+cond+` ORDER BY e.time, e.id`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var text string
		r, err := scanRow(rows, &text)
		if err != nil {
			return out, err
		}
		r.Text = text
		if err := in.Each(r); err != nil {
			return out, err
		}
		out.Rows++
	}
	return out, rows.Err()
}
