// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hermes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/url"
	"time"

	_ "modernc.org/sqlite" // the driver chatlog's own store uses
)

// DefaultBusy is how long a read waits for a lock Hermes holds before the pass gives the file up until the next one.
const DefaultBusy = 200 * time.Millisecond

// ToolOutputMax is the characters of a tool row read: an open exchange is read again whole at every pass, and a run of
// thousands of long tool outputs must not be gigabytes each time. The cut is said in the text.
const ToolOutputMax = 32768

// Reader reads one Hermes state.db, read-only. Each method is one short statement: no transaction stays open.
type Reader struct{ db *sql.DB }

// OpenIn names the file and how long a statement may wait for Hermes's lock; zero Busy is DefaultBusy, below zero none.
type OpenIn struct {
	Path string
	Busy time.Duration
}

// Open opens the file read-only (mode=ro, query_only): nothing of chatlog's can write it. A missing file is an error.
func Open(in OpenIn) (*Reader, error) {
	busy := in.Busy
	if busy == 0 {
		busy = DefaultBusy
	}
	busy = max(busy, 0)
	u := url.URL{Scheme: "file", OmitHost: true, Path: in.Path, RawQuery: fmt.Sprintf("mode=ro&_pragma=busy_timeout(%d)&_pragma=query_only(1)", busy.Milliseconds())}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Reader{db: db}, nil
}

// Close closes the file.
func (r *Reader) Close() error { return r.db.Close() }

// ChangesIn asks for the next batch: message ids above After, at most Max of them.
type ChangesIn struct {
	After int64
	Max   int
}

// ChangesOut is the batch: Hi its highest id (0 when nothing is new), Sessions the sessions it touches.
type ChangesOut struct {
	Hi       int64
	Count    int
	Sessions []string
}

// Changes finds the next batch. Ids are Hermes's rowids: a row with a lower id than one already committed is never
// committed later (one writer, autoincrement), so After..Hi is a range that does not change behind the reader.
func (r *Reader) Changes(ctx context.Context, in ChangesIn) (ChangesOut, error) {
	var out ChangesOut
	var hi sql.NullInt64
	err := r.db.QueryRowContext(ctx, `SELECT max(id), count(*) FROM (SELECT id FROM messages WHERE id > ? ORDER BY id LIMIT ?)`,
		in.After, in.Max).Scan(&hi, &out.Count)
	if err != nil || !hi.Valid {
		return out, err
	}
	out.Hi = hi.Int64
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT session_id FROM messages WHERE id > ? AND id <= ?`, in.After, out.Hi)
	if err != nil {
		return ChangesOut{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return ChangesOut{}, err
		}
		out.Sessions = append(out.Sessions, s)
	}
	return out, rows.Err()
}

// Session reads one session's row; a session the table does not hold is one with no cwd that has not ended.
func (r *Reader) Session(ctx context.Context, id string) (Session, error) {
	s := Session{ID: id}
	var cwd, root sql.NullString
	var ended sql.NullFloat64
	err := r.db.QueryRowContext(ctx, `SELECT cwd, git_repo_root, ended_at FROM sessions WHERE id = ?`, id).Scan(&cwd, &root, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	s.Cwd, s.Ended = cwd.String, ended.Valid
	if s.Cwd == "" {
		s.Cwd = root.String
	}
	return s, err
}

// MessagesIn names a session and the id range to read, both ends included.
type MessagesIn struct {
	Session  string
	From, To int64
}

// Messages reads a session's rows in the range, ascending; a row Hermes rewound away (neither active nor compacted) is not read.
func (r *Reader) Messages(ctx context.Context, in MessagesIn) ([]Message, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, role, CASE WHEN role = 'tool' AND length(content) > ?1
			THEN substr(content, 1, ?1) || '[... cut by chatlog at ' || ?1 || ' characters]' ELSE coalesce(content, '') END,
		coalesce(tool_call_id, ''), coalesce(tool_calls, ''),
		coalesce(message_uid, ''), timestamp, _compressed_summary FROM messages
		WHERE session_id = ?2 AND id >= ?3 AND id <= ?4 AND (active = 1 OR compacted = 1) ORDER BY id`, ToolOutputMax, in.Session, in.From, in.To)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var ts float64
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.ToolCallID, &m.ToolCalls, &m.UID, &ts, &m.Summary); err != nil {
			return nil, err
		}
		m.Time = unix(ts)
		out = append(out, m)
	}
	return out, rows.Err()
}

// unix turns Hermes's REAL seconds into a time, to the microsecond.
func unix(s float64) time.Time {
	sec, frac := math.Modf(s)
	return time.Unix(int64(sec), int64(math.Round(frac*1e6))*1e3).UTC()
}
