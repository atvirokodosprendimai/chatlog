// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// attention is the thin shell around the attention T (docs/hooks.md, "attention"): it reads the notes under
// attention.Prefix and the session's rows (store.AttentionRows, one read), adds the event that runs now (its own row is
// written after the notes act: a prompt's text, a stop's answer), and pipes them through FromRows, Score and Lines. It
// returns nil with the error when a read fails: the note then says nothing. A note that does not read is skipped and
// named in the error (the hook's log), never fatal.
func (d Deps) attention(ctx context.Context, in Input, answer string) (*attention.LinesOut, error) {
	kvs, err := d.kv(ctx, in, attention.Prefix)
	if err != nil {
		return nil, fmt.Errorf("attention: notes not read, nothing said: %w", err)
	}
	notes := make([]attention.Note, 0, len(kvs))
	for _, e := range kvs {
		key := strings.TrimPrefix(strings.TrimPrefix(e.Key, store.GlobalPrefix), attention.Prefix)
		notes = append(notes, attention.Note{Key: key, Value: e.Value})
	}
	p := attention.ParseNotes(attention.NotesIn{Notes: notes})
	var errs []error
	if len(p.Bad) > 0 {
		errs = append(errs, fmt.Errorf("attention: notes that do not read, skipped: %s", strings.Join(p.Bad, " ")))
	}
	got, err := d.Store.AttentionRows(ctx, store.AttentionRowsIn{Session: in.SessionID})
	if err != nil {
		return nil, errors.Join(append(errs, fmt.Errorf("attention: rows not read, nothing said: %w", err))...)
	}
	rows := make([]attention.Row, 0, len(got.Rows)+1)
	for _, e := range got.Rows {
		rows = append(rows, attention.Row{Event: e.Event, Input: e.Input, Output: e.Output})
	}
	switch in.Event {
	case "UserPromptSubmit":
		rows = append(rows, attention.Row{Event: in.Event, Input: Field(in.Prompt, d.Config.Hooks.Max())})
	case "Stop":
		rows = append(rows, attention.Row{Event: in.Event, Input: Field(answer, d.Config.Hooks.Max())})
	}
	ev := attention.FromRows(attention.RowsIn{Rows: rows})
	lines := attention.Lines(attention.Score(attention.In{Events: ev.Events, Points: p.Points, Src: p.Src, Turn: ev.Turn}))
	return &lines, errors.Join(errs...)
}
