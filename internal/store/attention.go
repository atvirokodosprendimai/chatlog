// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// DefaultAttentionRows is how many rows AttentionRows reads when its Limit is not set.
const DefaultAttentionRows = domain.AttentionDefaultRows

// AttentionRowsIn names a session, how many of its newest rows to read (<= 0: DefaultAttentionRows), and the marks a
// tool call's output must begin with to be read (exact, case-sensitive; none: no tool row is read).
type AttentionRowsIn struct {
	Session string
	Limit   int
	Marks   []string
}

// AttentionRowsOut is the rows read, oldest first, each with only its Event, Input and Output set.
type AttentionRowsOut struct {
	Rows []Event
}

// AttentionRows reads the session's own hook rows that can be an attention event: every prompt (UserPromptSubmit,
// its input the prompt), every turn's end (Stop, its input the last answer), and the tool call rows whose output
// begins with one of in.Marks. It only selects: the pure T (attention.FromRows) decides what each row is. A session
// with no id reads nothing: rows with an empty session belong to no one session.
func (s *Store) AttentionRows(ctx context.Context, in AttentionRowsIn) (AttentionRowsOut, error) {
	var out AttentionRowsOut
	if in.Session == "" {
		return out, nil
	}
	plan := domain.AttentionPlan(domain.AttentionPlanIn{Limit: in.Limit, Marks: in.Marks})
	args := []any{in.Session}
	for _, m := range in.Marks {
		args = append(args, m)
	}
	rows, err := s.r.QueryContext(ctx, `SELECT event, input, output FROM events WHERE session=? AND (
		event IN ('UserPromptSubmit','Stop')
		OR (event IN ('PreToolUse','PostToolUse','PostToolUseFailure','PermissionDenied') AND (`+strings.Join(plan.Conds, " OR ")+`)))
		ORDER BY id DESC LIMIT ?`, append(args, plan.Limit)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.Event, &e.Input, &e.Output); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, e)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	slices.Reverse(out.Rows) // read newest first to keep the newest Limit; handed back oldest first
	return out, nil
}
