// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package score is the score of one session from its record: how many of the user's prompts carry a correction.
package score

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The global notes that replace the default patterns when present: Go regular expressions, matched without case.
const (
	MarksKey = "hook/score/marks"
	SkipKey  = "hook/score/skip"
)

// DefaultMarks are the user's correction marks, accented or not (vel and vėl); the line is lowered first.
var DefaultMarks = regexp.MustCompile(`(?i):d|(^|[^a-z])v(e|ė)l([^a-z]|$)|kartojasi|pamir|nematau|ar tikrai|kod(e|ė)l ne|mokykis|i(s|š)mok|taigi buvo|sakiau`)

// DefaultSkip are the lines that are not the user's prompts: a fleet tick, a system notice, an empty line.
var DefaultSkip = regexp.MustCompile(`(?i)^fleet tick:|SYSTEM NOTIFICATION|^<task-notification>|^$`)

const defaultMarksSaid = ":D vel kartojasi pamir nematau 'ar tikrai' 'kodel ne' mokykis sakiau"

// CountIn is one prompt per line and the patterns; a nil pattern is its default.
type CountIn struct {
	Lines       []string
	Marks, Skip *regexp.Regexp
}

// CountOut is the prompts and the corrections among them.
type CountOut struct {
	Prompts, Corrections int
}

// Count counts the lines Skip does not match as prompts, and those whose lowered text Marks matches as corrections.
func Count(in CountIn) CountOut {
	marks, skip := in.Marks, in.Skip
	if marks == nil {
		marks = DefaultMarks
	}
	if skip == nil {
		skip = DefaultSkip
	}
	var out CountOut
	for _, l := range in.Lines {
		if skip.MatchString(l) {
			continue
		}
		out.Prompts++
		if marks.MatchString(strings.ToLower(l)) {
			out.Corrections++
		}
	}
	return out
}

// Rate is corrections per prompt with two decimals; 0.00 when there is no prompt.
func (c CountOut) Rate() string {
	if c.Prompts == 0 {
		return "0.00"
	}
	return fmt.Sprintf("%.2f", float64(c.Corrections)/float64(c.Prompts))
}

// SessionIn is the session to score and the clock that dates the score.
type SessionIn struct {
	Store   *store.Store
	Session string
	Now     time.Time
}

// SessionOut is the score of a session, the UTC date it was taken and what the marks were.
type SessionOut struct {
	CountOut
	Session, Date, MarksSaid string
}

// Line is the score as one line: session=S prompts=P corrections=C rate=R.
func (o SessionOut) Line() string {
	return fmt.Sprintf("session=%s prompts=%d corrections=%d rate=%s", o.Session, o.Prompts, o.Corrections, o.Rate())
}

// KVLine is the note to write: score/<date>/<session's first 8> = its value.
func (o SessionOut) KVLine() string {
	sid := o.Session[:min(8, len(o.Session))]
	return fmt.Sprintf("score/%s/%s = %s M prompts %d, corrections %d (rate %s) by chatlog score; marks: %s", o.Date, sid, o.Date, o.Prompts, o.Corrections, o.Rate(), o.MarksSaid)
}

// Patterns is the marks and the skip in force: the global notes MarksKey and SkipKey where written, else the defaults.
// Written says the marks note exists: the wake digest shows scores only then, so nobody sees them unasked.
type Patterns struct {
	CountIn
	Said    string
	Written bool
}

// ReadPatterns reads the patterns from the global notes; a note that does not compile is an error that names it.
func ReadPatterns(ctx context.Context, st *store.Store) (Patterns, error) {
	p := Patterns{CountIn: CountIn{Marks: DefaultMarks, Skip: DefaultSkip}, Said: defaultMarksSaid}
	notes, err := st.KVRead(ctx, store.GlobalProject, []string{store.GlobalPrefix + MarksKey, store.GlobalPrefix + SkipKey}, nil, time.Time{})
	if err != nil {
		return p, err
	}
	for _, n := range notes {
		re, err := regexp.Compile("(?i)" + n.Value)
		if err == nil && re.MatchString("") {
			err = errors.New("it matches every line, the empty one too")
		}
		if err != nil {
			return p, fmt.Errorf("score: the note global/%s: %w", n.Key, err)
		}
		switch n.Key {
		case MarksKey:
			p.Marks, p.Said, p.Written = re, store.GlobalPrefix+MarksKey, true
		case SkipKey:
			p.Skip = re
		}
	}
	return p, nil
}

// Session scores a session: each exchange's words, newlines made spaces, is a line to Count, with the patterns of the
// global notes MarksKey and SkipKey where they are written.
func Session(ctx context.Context, in SessionIn) (SessionOut, error) {
	out := SessionOut{Session: in.Session, Date: in.Now.UTC().Format("2006-01-02"), MarksSaid: defaultMarksSaid}
	if in.Session == "" {
		return out, errors.New("score: name a session")
	}
	p, err := ReadPatterns(ctx, in.Store)
	if err != nil {
		return out, err
	}
	ci := p.CountIn
	out.MarksSaid = p.Said
	err = in.Store.Export(ctx, in.Session, func(r store.Row) error {
		ci.Lines = append(ci.Lines, strings.ReplaceAll(r.Words, "\n", " "))
		return nil
	})
	if err != nil {
		return out, err
	}
	out.CountOut = Count(ci)
	return out, nil
}
