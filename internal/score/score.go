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
	var out CountOut
	for _, l := range in.Lines {
		if in.Skip != nil && in.Skip.MatchString(l) || in.Skip == nil && l == "" {
			continue
		}
		out.Prompts++
		if in.Marks != nil && in.Marks.MatchString(strings.ToLower(l)) {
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

// SessionIn is the session to score, the clock that dates the score and the roles (zero reads the defaults).
type SessionIn struct {
	Store   *store.Store
	Session string
	Now     time.Time
	Roles   system.Roles
}

// SessionOut is the score of a session, the UTC date it was taken, what the marks were and the shelf its note goes
// under (the role scores).
type SessionOut struct {
	CountOut
	Session, Date, MarksSaid, Scores string
}

// Line is the score as one line: session=S prompts=P corrections=C rate=R.
func (o SessionOut) Line() string {
	return fmt.Sprintf("session=%s prompts=%d corrections=%d rate=%s", o.Session, o.Prompts, o.Corrections, o.Rate())
}

// KVLine is the note to write: <scores><date>/<session's first 8> = its value.
func (o SessionOut) KVLine() string {
	sid := o.Session[:min(8, len(o.Session))]
	return fmt.Sprintf("%s%s/%s = %s prompts %d, corrections %d (rate %s) by chatlog score; marks: %s", o.Scores, o.Date, sid, o.Date, o.Prompts, o.Corrections, o.Rate(), o.MarksSaid)
}

// Patterns is the marks and the skip in force: the global notes MarksKeyOf and SkipKeyOf where written, else the roles
// score_marks and score_skip. Said names where the marks came from (a note key). Written says the marks note exists:
// the wake digest shows scores only then, so nobody sees them unasked.
type Patterns struct {
	CountIn
	Said    string
	Written bool
}

var errEveryLine = errors.New("it matches every line, the empty one too")

// ReadPatterns is ReadPatternsWith every role at its default.
func ReadPatterns(ctx context.Context, st *store.Store) (Patterns, error) {
	return ReadPatternsWith(ctx, st, system.Roles{})
}

// ReadPatternsWith reads the patterns from the roles and the global notes, each compiled without case; a role holding
// none ("-") is a nil pattern (no marks; only the empty line skipped). A note that does not compile, or matches the
// empty line, is an error that names it; so is a marks role that matches the empty line.
func ReadPatternsWith(ctx context.Context, st *store.Store, r system.Roles) (Patterns, error) {
	p := Patterns{Said: system.Root + "score_marks"}
	var err error
	if p.Marks, err = rolePattern(r, "score_marks"); err == nil && p.Marks != nil && p.Marks.MatchString("") {
		err = fmt.Errorf("score: the role %sscore_marks: %w", system.Root, errEveryLine)
	}
	if err != nil {
		return p, err
	}
	if p.Skip, err = rolePattern(r, "score_skip"); err != nil {
		return p, err
	}
	marksKey, skipKey := MarksKeyOf(r), SkipKeyOf(r)
	notes, err := st.KVRead(ctx, store.GlobalProject, []string{store.GlobalPrefix + marksKey, store.GlobalPrefix + skipKey}, nil, time.Time{})
	if err != nil {
		return p, err
	}
	for _, n := range notes {
		re, err := regexp.Compile("(?i)" + n.Value)
		if err == nil && re.MatchString("") {
			err = errEveryLine
		}
		if err != nil {
			return p, fmt.Errorf("score: the note global/%s: %w", n.Key, err)
		}
		switch n.Key {
		case marksKey:
			p.Marks, p.Said, p.Written = re, store.GlobalPrefix+marksKey, true
		case skipKey:
			p.Skip = re
		}
	}
	return p, nil
}

// rolePattern is a pattern role's value compiled without case, as the notes are; nil when the role holds none.
func rolePattern(r system.Roles, role string) (*regexp.Regexp, error) {
	v := r.Value(role)
	if v == system.None || v == "" {
		return nil, nil
	}
	re, err := regexp.Compile("(?i)" + v)
	if err != nil {
		return nil, fmt.Errorf("score: the role %s%s: %w", system.Root, role, err)
	}
	return re, nil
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
