// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package score is the score of one session from its record: how many of the user's prompts carry a correction.
// It is the shell: it reads the roles, the global notes and the session's rows, and hands plain values to the pure
// T in internal/score/domain.
package score

import (
	"context"
	"errors"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/score/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// MarksKeyOf and SkipKeyOf are the global notes that replace the patterns of the roles score_marks and score_skip when
// present: Go regular expressions under the hooks prefix, matched without case.
func MarksKeyOf(r system.Roles) string { return r.Prefix("hooks") + "score/marks" }
func SkipKeyOf(r system.Roles) string  { return r.Prefix("hooks") + "score/skip" }

// MarksKey and SkipKey are the notes with every role at its default.
var (
	MarksKey = MarksKeyOf(system.Roles{})
	SkipKey  = SkipKeyOf(system.Roles{})
)

// CountIn is one prompt per line and the patterns; a nil Marks matches no line, a nil Skip skips the empty line only.
type CountIn = domain.CountIn

// CountOut is the prompts and the corrections among them.
type CountOut = domain.CountOut

// Count counts the lines Skip does not match as prompts, and those whose lowered text Marks matches as corrections.
func Count(in CountIn) CountOut { return domain.Count(in) }

// SessionIn is the session to score, the clock that dates the score and the roles (zero reads the defaults).
type SessionIn struct {
	Store   *store.Store
	Session string
	Now     time.Time
	Roles   system.Roles
}

// SessionOut is the score of a session, the UTC date it was taken, what the marks were and the shelf its note goes
// under (the role scores); Line and KVLine print it.
type SessionOut = domain.ScoreOut

// Patterns is the marks and the skip in force: the global notes MarksKeyOf and SkipKeyOf where written, else the roles
// score_marks and score_skip. Said names where the marks came from (a note key). Written says the marks note exists:
// the wake digest shows scores only then, so nobody sees them unasked.
type Patterns = domain.PatternsOut

// ReadPatterns is ReadPatternsWith every role at its default.
func ReadPatterns(ctx context.Context, st *store.Store) (Patterns, error) {
	return ReadPatternsWith(ctx, st, system.Roles{})
}

// ReadPatternsWith reads the patterns from the roles and the global notes, each compiled without case; a role holding
// none ("-") is a nil pattern (no marks; only the empty line skipped). A note that does not compile, or matches the
// empty line, is an error that names it; so is a marks role that matches the empty line.
func ReadPatternsWith(ctx context.Context, st *store.Store, r system.Roles) (Patterns, error) {
	in := patternsIn(r)
	notes, err := st.KVRead(ctx, store.GlobalProject, []string{store.GlobalPrefix + in.MarksKey, store.GlobalPrefix + in.SkipKey}, nil, time.Time{})
	if err != nil {
		// The roles were read before the notes: a role error is the one to report first.
		p, perr := domain.Patterns(in)
		if perr != nil {
			return p, perr
		}
		return p, err
	}
	in.Notes = notesOf(notes)
	return domain.Patterns(in)
}

// Session scores a session: each exchange's words, newlines made spaces, is a line to Count, with the patterns
// ReadPatternsWith gives for in.Roles.
func Session(ctx context.Context, in SessionIn) (SessionOut, error) {
	out := SessionOut{Session: in.Session, Date: in.Now.UTC().Format("2006-01-02"), Scores: in.Roles.Prefix("scores")}
	if in.Session == "" {
		return out, errors.New("score: name a session")
	}
	p, err := ReadPatternsWith(ctx, in.Store, in.Roles)
	if err != nil {
		return out, err
	}
	var words []string
	err = in.Store.Export(ctx, in.Session, func(r store.Row) error {
		words = append(words, r.Words)
		return nil
	})
	if err != nil {
		out.MarksSaid = p.Said
		return out, err
	}
	return domain.Score(domain.ScoreIn{Session: out.Session, Date: out.Date, Scores: out.Scores, Words: words, Patterns: p}), nil
}
