// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"regexp"
	"testing"
)

func re(s string) *regexp.Regexp { return regexp.MustCompile("(?i)" + s) }

func TestCount(t *testing.T) {
	defMarks := re(`wrong|\bredo\b|i said`)
	defSkip := re(`^tick:|^<task-notification>|^$`)
	for _, c := range []struct {
		name string
		in   CountIn
		want CountOut
	}{
		{"defaults", CountIn{[]string{"tick: x", "fix the build", "wrong again", "I said so", "<task-notification>done", "", "wrongly"}, defMarks, defSkip}, CountOut{4, 3}},
		{"made up", CountIn{[]string{"tick: run", "redo it", "REDO", "not that one", "redone", ""}, re(`\bredo\b|not that`), re(`^tick:|^$`)}, CountOut{4, 3}},
		{"none", CountIn{[]string{"wrong again", "", "x"}, nil, nil}, CountOut{2, 0}},
		{"no lines", CountIn{nil, defMarks, defSkip}, CountOut{0, 0}},
		{"nil skip keeps the empty line out only", CountIn{[]string{"", "tick: x"}, defMarks, nil}, CountOut{1, 0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Count(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRate(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CountOut
		want string
	}{
		{"two of three", CountOut{3, 2}, "0.67"},
		{"nothing", CountOut{}, "0.00"},
		{"one of four", CountOut{4, 1}, "0.25"},
		{"all", CountOut{2, 2}, "1.00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.Rate(); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
		})
	}
}

// patOut is what a PatternsOut is compared by: the pattern sources, Said and Written.
type patOut struct {
	marks, skip, said string
	written           bool
}

func flat(p PatternsOut) patOut {
	o := patOut{said: p.Said, written: p.Written}
	if p.Marks != nil {
		o.marks = p.Marks.String()
	}
	if p.Skip != nil {
		o.skip = p.Skip.String()
	}
	return o
}

func TestPatterns(t *testing.T) {
	base := PatternsIn{MarksRole: `wrong`, SkipRole: `^tick:`, Root: "system/", None: "-", MarksKey: "hook/score/marks", SkipKey: "hook/score/skip", GlobalPrefix: "global/"}
	with := func(f func(*PatternsIn)) PatternsIn {
		in := base
		f(&in)
		return in
	}
	for _, c := range []struct {
		name    string
		in      PatternsIn
		want    patOut
		wantErr string
	}{
		{"roles only", base, patOut{"(?i)wrong", "(?i)^tick:", "system/score_marks", false}, ""},
		{"roles none", with(func(i *PatternsIn) { i.MarksRole, i.SkipRole = "-", "-" }), patOut{"", "", "system/score_marks", false}, ""},
		{"roles empty", with(func(i *PatternsIn) { i.MarksRole, i.SkipRole = "", "" }), patOut{"", "", "system/score_marks", false}, ""},
		{"marks note replaces the role", with(func(i *PatternsIn) { i.Notes = map[string]string{"hook/score/marks": "build"} }),
			patOut{"(?i)build", "(?i)^tick:", "global/hook/score/marks", true}, ""},
		{"skip note replaces the role", with(func(i *PatternsIn) { i.Notes = map[string]string{"hook/score/skip": "^fix "} }),
			patOut{"(?i)wrong", "(?i)^fix ", "system/score_marks", false}, ""},
		{"both notes", with(func(i *PatternsIn) { i.Notes = map[string]string{"hook/score/skip": "^a", "hook/score/marks": "b"} }),
			patOut{"(?i)b", "(?i)^a", "global/hook/score/marks", true}, ""},
		{"a note under another key is not read", with(func(i *PatternsIn) { i.Notes = map[string]string{"hk/score/marks": "build"} }),
			patOut{"(?i)wrong", "(?i)^tick:", "system/score_marks", false}, ""},
		{"marks role does not compile", with(func(i *PatternsIn) { i.MarksRole = "(" }), patOut{"", "", "system/score_marks", false},
			"score: the role system/score_marks: error parsing regexp: missing closing ): `(?i)(`"},
		{"marks role matches every line", with(func(i *PatternsIn) { i.MarksRole = "x*" }), patOut{"(?i)x*", "", "system/score_marks", false},
			"score: the role system/score_marks: it matches every line, the empty one too"},
		{"skip role does not compile", with(func(i *PatternsIn) { i.SkipRole = "[" }), patOut{"(?i)wrong", "", "system/score_marks", false},
			"score: the role system/score_skip: error parsing regexp: missing closing ]: `[`"},
		{"marks note does not compile", with(func(i *PatternsIn) { i.Notes = map[string]string{"hook/score/marks": "("} }),
			patOut{"(?i)wrong", "(?i)^tick:", "system/score_marks", false}, "score: the note global/hook/score/marks: error parsing regexp: missing closing ): `(?i)(`"},
		{"skip note matches every line", with(func(i *PatternsIn) { i.Notes = map[string]string{"hook/score/skip": ".*"} }),
			patOut{"(?i)wrong", "(?i)^tick:", "system/score_marks", false}, "score: the note global/hook/score/skip: it matches every line, the empty one too"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Patterns(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if f := flat(got); f != c.want {
				t.Errorf("%+v, want %+v", f, c.want)
			}
		})
	}
}

func TestScore(t *testing.T) {
	pat := PatternsOut{CountIn: CountIn{Marks: re(`\bredo\b`), Skip: re(`^tick:`)}, Said: "system/score_marks"}
	for _, c := range []struct {
		name string
		in   ScoreIn
		want ScoreOut
	}{
		{"made up", ScoreIn{"s1abcdefgh", "2026-11-29", "tally/", []string{"fix the build", "wrong\nagain", "redo that", "tick: x"}, pat},
			ScoreOut{CountOut{3, 1}, "s1abcdefgh", "2026-11-29", "system/score_marks", "tally/"}},
		{"a newline becomes a space", ScoreIn{"s", "d", "p/", []string{"x\nredo"}, pat}, ScoreOut{CountOut{1, 1}, "s", "d", "system/score_marks", "p/"}},
		{"no words", ScoreIn{"s", "d", "p/", nil, pat}, ScoreOut{CountOut{0, 0}, "s", "d", "system/score_marks", "p/"}},
		{"no patterns", ScoreIn{"s", "d", "p/", []string{"redo", ""}, PatternsOut{}}, ScoreOut{CountOut{1, 0}, "s", "d", "", "p/"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Score(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestLines(t *testing.T) {
	for _, c := range []struct {
		name       string
		in         ScoreOut
		line, note string
	}{
		{"defaults", ScoreOut{CountOut{4, 1}, "s1abcdefgh", "2026-11-29", "system/score_marks", "score/"},
			"session=s1abcdefgh prompts=4 corrections=1 rate=0.25",
			"score/2026-11-29/s1abcdef = 2026-11-29 prompts 4, corrections 1 (rate 0.25) by chatlog score; marks: system/score_marks"},
		{"made up", ScoreOut{CountOut{3, 1}, "s1abcdefgh", "2026-11-29", "system/score_marks", "tally/"},
			"session=s1abcdefgh prompts=3 corrections=1 rate=0.33",
			"tally/2026-11-29/s1abcdef = 2026-11-29 prompts 3, corrections 1 (rate 0.33) by chatlog score; marks: system/score_marks"},
		{"short session id", ScoreOut{CountOut{}, "s2", "2026-01-02", "m", "score/"},
			"session=s2 prompts=0 corrections=0 rate=0.00",
			"score/2026-01-02/s2 = 2026-01-02 prompts 0, corrections 0 (rate 0.00) by chatlog score; marks: m"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.Line(); got != c.line {
				t.Errorf("line %s, want %s", got, c.line)
			}
			if got := c.in.KVLine(); got != c.note {
				t.Errorf("note %s, want %s", got, c.note)
			}
		})
	}
}
