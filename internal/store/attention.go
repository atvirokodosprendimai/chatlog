// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
)

// DefaultAttentionRows is how many rows AttentionRows reads when its Limit is not set.
const DefaultAttentionRows = 2000

// AttentionRowsIn names a session and how many of its newest rows to read (<= 0: DefaultAttentionRows).
type AttentionRowsIn struct {
	Session string
	Limit   int
}

// AttentionRowsOut is the rows read, oldest first, each with only its Event, Input and Output set.
type AttentionRowsOut struct {
	Rows []Event
}

// AttentionRows reads the session's own hook rows that can be an attention event: every prompt (UserPromptSubmit,
// its input the prompt), every turn's end (Stop, its input the last answer), and the tool call rows whose output
// reads as a failure or a refusal. The LIKE is only a prefilter that keeps plain calls out of the read (SQLite LIKE
// is ASCII case-insensitive, as the T's match is); the pure T (attention.FromRows) decides what each row is.
func (s *Store) AttentionRows(ctx context.Context, in AttentionRowsIn) (AttentionRowsOut, error) {
	var out AttentionRowsOut
	limit := in.Limit
	if limit <= 0 {
		limit = DefaultAttentionRows
	}
	rows, err := s.r.QueryContext(ctx, `SELECT event, input, output FROM events WHERE session=? AND (
		event IN ('UserPromptSubmit','Stop')
		OR (event IN ('PreToolUse','PostToolUse','PostToolUseFailure','PermissionDenied')
			AND (output LIKE '[failed]%' OR output LIKE '%refused%' OR output LIKE '%denied%' OR output LIKE '%hook%')))
		ORDER BY id DESC LIMIT ?`, in.Session, limit)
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
