// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the session score: counting corrections among prompts, deciding which patterns are
// in force from role values and note values already read, and the lines a score prints. It reads nothing and calls nothing.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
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

// PatternsIn is what the patterns are decided from, all plain strings already read: the values of the roles
// score_marks and score_skip, the role root name (for messages), the word a role holds when it holds none, the keys of
// the marks and skip notes, the notes read as key -> value (a key absent was not written) and the global prefix.
type PatternsIn struct {
	MarksRole, SkipRole string
	Root, None          string
	MarksKey, SkipKey   string
	Notes               map[string]string
	GlobalPrefix        string
}

// PatternsOut is the marks and the skip in force. Said names where the marks came from (a note key). Written says the
// marks note exists: the wake digest shows scores only then, so nobody sees them unasked.
type PatternsOut struct {
	CountIn
	Said    string
	Written bool
}

var errEveryLine = errors.New("it matches every line, the empty one too")

// Patterns decides the patterns: the notes where written, else the roles, each compiled without case; a role holding
// none (the None word or nothing) is a nil pattern. A pattern that does not compile, or a marks pattern or note that
// matches the empty line, is an error that names it. On an error the out carries what was decided before it.
func Patterns(in PatternsIn) (PatternsOut, error) {
	p := PatternsOut{Said: in.Root + "score_marks"}
	var err error
	if p.Marks, err = rolePattern(in, "score_marks", in.MarksRole); err == nil && p.Marks != nil && p.Marks.MatchString("") {
		err = fmt.Errorf("score: the role %sscore_marks: %w", in.Root, errEveryLine)
	}
	if err != nil {
		return p, err
	}
	if p.Skip, err = rolePattern(in, "score_skip", in.SkipRole); err != nil {
		return p, err
	}
	keys := make([]string, 0, len(in.Notes))
	for k := range in.Notes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		re, err := regexp.Compile("(?i)" + in.Notes[k])
		if err == nil && re.MatchString("") {
			err = errEveryLine
		}
		if err != nil {
			return p, fmt.Errorf("score: the note global/%s: %w", k, err)
		}
		switch k {
		case in.MarksKey:
			p.Marks, p.Said, p.Written = re, in.GlobalPrefix+in.MarksKey, true
		case in.SkipKey:
			p.Skip = re
		}
	}
	return p, nil
}

// rolePattern is a pattern role's value compiled without case, as the notes are; nil when the role holds none.
func rolePattern(in PatternsIn, role, v string) (*regexp.Regexp, error) {
	if v == in.None || v == "" {
		return nil, nil
	}
	re, err := regexp.Compile("(?i)" + v)
	if err != nil {
		return nil, fmt.Errorf("score: the role %s%s: %w", in.Root, role, err)
	}
	return re, nil
}

// ScoreIn is the session's words as the record gave them (an exchange's words may hold newlines), the patterns in
// force, the UTC date the score is taken and the shelf its note goes under.
type ScoreIn struct {
	Session, Date, Scores string
	Words                 []string
	Patterns              PatternsOut
}

// ScoreOut is the score of a session, the UTC date it was taken, what the marks were and the shelf its note goes
// under (the role scores).
type ScoreOut struct {
	CountOut
	Session, Date, MarksSaid, Scores string
}

// PromptLine is an exchange's words as the line Count reads: newlines made spaces. Whatever decides on a prompt by the
// Skip pattern (the score, and the attention hook through its shell) reads the prompt through here, so they agree.
func PromptLine(words string) string { return strings.ReplaceAll(words, "\n", " ") }

// Score scores a session: each exchange's words, newlines made spaces, is a line to Count.
func Score(in ScoreIn) ScoreOut {
	lines := make([]string, len(in.Words))
	for i, w := range in.Words {
		lines[i] = PromptLine(w)
	}
	ci := in.Patterns.CountIn
	ci.Lines = append(ci.Lines, lines...)
	return ScoreOut{CountOut: Count(ci), Session: in.Session, Date: in.Date, MarksSaid: in.Patterns.Said, Scores: in.Scores}
}

// Line is the score as one line: session=S prompts=P corrections=C rate=R.
func (o ScoreOut) Line() string {
	return fmt.Sprintf("session=%s prompts=%d corrections=%d rate=%s", o.Session, o.Prompts, o.Corrections, o.Rate())
}

// KVLine is the note to write: <scores><date>/<session's first 8> = its value.
func (o ScoreOut) KVLine() string {
	sid := o.Session[:min(8, len(o.Session))]
	return fmt.Sprintf("%s%s/%s = %s prompts %d, corrections %d (rate %s) by chatlog score; marks: %s", o.Scores, o.Date, sid, o.Date, o.Prompts, o.Corrections, o.Rate(), o.MarksSaid)
}
