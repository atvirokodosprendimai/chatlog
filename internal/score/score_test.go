// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package score

import (
	"context"
	"path/filepath"

	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// rolesOf is the roles of a made-up setup: its role notes, key and value.
func rolesOf(kv ...string) system.Roles {
	var notes []system.Note
	for i := 0; i+1 < len(kv); i += 2 {
		notes = append(notes, system.Note{Key: kv[i], Value: kv[i+1]})
	}
	return system.Resolve(system.ResolveIn{Notes: notes}).Roles
}

// Count with the patterns of the roles: the defaults, a made-up setup's, and none.
func TestCountSkipsAndFindsTheMarksOfTheRoles(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles system.Roles
		lines []string
		want  CountOut
	}{
		{"defaults", system.Roles{}, []string{"tick: x", "fix the build", "wrong again", "I said so", "<task-notification>done", "", "wrongly"}, CountOut{5, 2}},
		{"made up", rolesOf("system/score_marks", `\bredo\b|not that`, "system/score_skip", `^tick:|^$`), []string{"tick: run", "redo it", "REDO", "not that one", "redone", ""}, CountOut{4, 3}},
		{"none", rolesOf("system/score_marks", "-", "system/score_skip", "-"), []string{"wrong again", "", "x"}, CountOut{2, 0}},
	} {
		marks, err := rolePattern(c.roles, "score_marks")
		if err != nil {
			t.Fatal(err)
		}
		skip, err := rolePattern(c.roles, "score_skip")
		if err != nil {
			t.Fatal(err)
		}
		if got := Count(CountIn{Lines: c.lines, Marks: marks, Skip: skip}); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	if r := (CountOut{3, 2}).Rate(); r != "0.67" {
		t.Errorf("rate %s", r)
	}
	if r := (CountOut{}).Rate(); r != "0.00" {
		t.Errorf("rate of nothing %s", r)
	}
	if MarksKey != "hook/score/marks" || SkipKey != "hook/score/skip" {
		t.Errorf("default keys %s %s", MarksKey, SkipKey)
	}
}

func TestSessionReadsTheRecordTheRolesAndTheNotes(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	var rows []store.Row
	for i, w := range []string{"fix the build", "wrong\nagain", "redo that", "tick: x"} {
		u := string(rune('a' + i))
		rows = append(rows, store.Row{UUID: u, Session: "s1abcdefgh", Source: "f", Time: at.Add(time.Duration(i) * time.Minute), End: at, Project: "p", Words: w, Sha: u, Text: w})
	}
	rows = append(rows, store.Row{UUID: "other", Session: "s2", Source: "f", Time: at, End: at, Project: "p", Words: "wrong", Sha: "o", Text: "x"})
	if err := s.Apply(ctx, "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 23, 30, 0, 0, time.FixedZone("EET", 2*3600)) // 21:30 UTC: the date is UTC's
	madeUp := rolesOf("system/score_marks", `\bredo\b`, "system/score_skip", `^tick:`, "system/scores", "tally/", "system/hooks", "hk/")
	score := func(r system.Roles) SessionOut {
		t.Helper()
		out, err := Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now, Roles: r})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, c := range []struct {
		name       string
		roles      system.Roles
		line, note string
	}{
		{"defaults", system.Roles{}, "session=s1abcdefgh prompts=4 corrections=1 rate=0.25",
			"score/2026-11-29/s1abcdef = 2026-11-29 prompts 4, corrections 1 (rate 0.25) by chatlog score; marks: system/score_marks"},
		{"made up", madeUp, "session=s1abcdefgh prompts=3 corrections=1 rate=0.33",
			"tally/2026-11-29/s1abcdef = 2026-11-29 prompts 3, corrections 1 (rate 0.33) by chatlog score; marks: system/score_marks"},
	} {
		if out := score(c.roles); out.Line() != c.line || out.KVLine() != c.note {
			t.Errorf("%s:\n%s\n%s\nwant\n%s\n%s", c.name, out.Line(), out.KVLine(), c.line, c.note)
		}
	}
	// A marks note under the made-up hooks prefix replaces the role; one under the default prefix is not read.
	if _, err := s.KVWrite(ctx, store.GlobalProject, map[string]string{MarksKeyOf(madeUp): "build", MarksKey: "wrong"}, nil); err != nil {
		t.Fatal(err)
	}
	if out := score(madeUp); out.Line() != "session=s1abcdefgh prompts=3 corrections=1 rate=0.33" || out.MarksSaid != "global/hk/score/marks" {
		t.Fatalf("the marks of the note replace the role: %s marks %s", out.Line(), out.MarksSaid)
	}
	if _, err := s.KVWrite(ctx, store.GlobalProject, map[string]string{SkipKeyOf(madeUp): "^fix "}, nil); err != nil {
		t.Fatal(err)
	}
	if out := score(madeUp); out.Line() != "session=s1abcdefgh prompts=3 corrections=0 rate=0.00" {
		t.Fatalf("the skip of the note replaces the role (the tick counts now): %s", out.Line())
	}
	if _, err := s.KVWrite(ctx, store.GlobalProject, map[string]string{MarksKeyOf(madeUp): "("}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now, Roles: madeUp}); err == nil {
		t.Fatal("marks that do not compile must be an error, not a silent default")
	}
	if _, err := Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now, Roles: rolesOf("system/score_marks", "x*")}); err == nil {
		t.Fatal("a marks role that matches every line must be an error")
	}
	if _, err := Session(ctx, SessionIn{Store: s, Now: now}); err == nil {
		t.Fatal("no session must be refused: an empty one would read every exchange")
	}
}
