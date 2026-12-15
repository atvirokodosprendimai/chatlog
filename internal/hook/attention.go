// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"fmt"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
	"github.com/atvirokodosprendimai/chatlog/internal/hook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/score"
	scoredomain "github.com/atvirokodosprendimai/chatlog/internal/score/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// attention is the thin shell around the attention T (docs/hooks.md, "attention"): it reads the notes under
// attention.Prefix and the session's rows (store.AttentionRows, one read), adds the event that runs now (its own row is
// written after the notes act: a prompt's text, a stop's answer), and pipes them through FromRows, Score and Lines. It
// returns nil with the error when a read fails: the note then says nothing. A note that does not read is skipped and
// named in bad (its key as stored) for the prompt to name, never fatal.
func (d Deps) attention(ctx context.Context, in Input, answer string) (*attention.LinesOut, []string, error) {
	kvs, err := d.kv(ctx, in, attention.Prefix)
	if err != nil {
		return nil, nil, fmt.Errorf("attention: notes not read, nothing said: %w", err)
	}
	notes := make([]attention.Note, 0, len(kvs))
	for _, e := range kvs {
		key := domain.NoteKey(domain.NoteKeyIn{Key: e.Key, GlobalPrefix: store.GlobalPrefix, Prefix: attention.Prefix}).Key
		notes = append(notes, attention.Note{Key: key, Value: e.Value})
	}
	p := attention.ParseNotes(attention.NotesIn{Notes: notes})
	bad := domain.BadKeys(domain.BadKeysIn{Prefix: attention.Prefix, Keys: p.Bad}).Keys
	got, err := d.Store.AttentionRows(ctx, store.AttentionRowsIn{Session: in.SessionID, Marks: attention.Marks})
	if err != nil {
		return nil, bad, fmt.Errorf("attention: rows not read, nothing said: %w", err)
	}
	rows := make([]attention.Row, 0, len(got.Rows)+1)
	for _, e := range got.Rows {
		rows = append(rows, attention.Row{Event: e.Event, Input: e.Input, Output: e.Output})
	}
	if r := domain.RowInput(domain.RowInputIn{Event: in.Event, Prompt: in.Prompt, Answer: answer}); r.Has {
		rows = append(rows, attention.Row{Event: in.Event, Input: Field(r.Input, d.Config.Hooks.Max())})
	}
	pat, err := score.ReadPatternsWith(ctx, d.Store, d.roles)
	if err != nil {
		// A bad marks or skip note or role must not silence attention: it goes on with no skip (every prompt the person's)
		// and the error, which names the note, is shown at the prompt with the notes that do not read.
		bad = append(bad, fmt.Sprintf("attention: skip not read, no prompt skipped: %v", err))
	}
	// The translator between the two contexts: the pattern and the line a prompt is matched as are the score's.
	var skip func(prompt string) bool
	if err == nil && pat.Skip != nil {
		skip = func(prompt string) bool { return pat.Skip.MatchString(scoredomain.PromptLine(prompt)) }
	}
	ev := attention.FromRows(attention.RowsIn{Rows: rows, Skip: skip})
	lines := attention.Lines(attention.Score(attention.In{Events: ev.Events, Points: p.Points, Src: p.Src, Turn: ev.Turn}))
	return &lines, bad, nil
}
