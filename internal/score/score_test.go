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

// The logic of the score is tested in internal/score/domain; this is the shell on a real store: rows and notes in, the
// score out. The steps run in order on one store, each writing the notes it names before it scores.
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
	for _, c := range []struct {
		name    string
		notes   map[string]string // global notes written before this step
		session string
		roles   system.Roles
		wantErr bool
		line    string
		kvline  string
		said    string
	}{
		{name: "defaults", session: "s1abcdefgh", line: "session=s1abcdefgh prompts=4 corrections=1 rate=0.25",
			kvline: "score/2026-11-29/s1abcdef = 2026-11-29 prompts 4, corrections 1 (rate 0.25) by chatlog score; marks: system/score_marks", said: "system/score_marks"},
		{name: "made up", session: "s1abcdefgh", roles: madeUp, line: "session=s1abcdefgh prompts=3 corrections=1 rate=0.33",
			kvline: "tally/2026-11-29/s1abcdef = 2026-11-29 prompts 3, corrections 1 (rate 0.33) by chatlog score; marks: system/score_marks", said: "system/score_marks"},
		{name: "a marks note under the made-up prefix replaces the role, one under the default prefix is not read",
			notes: map[string]string{MarksKeyOf(madeUp): "build", MarksKey: "wrong"}, session: "s1abcdefgh", roles: madeUp,
			line: "session=s1abcdefgh prompts=3 corrections=1 rate=0.33", said: "global/hk/score/marks"},
		{name: "the skip note replaces the role (the tick counts now)", notes: map[string]string{SkipKeyOf(madeUp): "^fix "}, session: "s1abcdefgh", roles: madeUp,
			line: "session=s1abcdefgh prompts=3 corrections=0 rate=0.00", said: "global/hk/score/marks"},
		{name: "marks that do not compile are an error, not a silent default", notes: map[string]string{MarksKeyOf(madeUp): "("}, session: "s1abcdefgh", roles: madeUp, wantErr: true},
		{name: "a marks role that matches every line is an error", session: "s1abcdefgh", roles: rolesOf("system/score_marks", "x*"), wantErr: true},
		{name: "no session is refused: an empty one would read every exchange", roles: madeUp, wantErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if len(c.notes) > 0 {
				if _, err := s.KVWrite(ctx, store.GlobalProject, c.notes, nil); err != nil {
					t.Fatal(err)
				}
			}
			out, err := Session(ctx, SessionIn{Store: s, Session: c.session, Now: now, Roles: c.roles})
			if (err != nil) != c.wantErr {
				t.Fatalf("error %v, want error %v", err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if out.Line() != c.line || out.MarksSaid != c.said || c.kvline != "" && out.KVLine() != c.kvline {
				t.Errorf("%s\n%s marks %s\nwant\n%s\n%s marks %s", out.Line(), out.KVLine(), out.MarksSaid, c.line, c.kvline, c.said)
			}
		})
	}
	if MarksKey != "hook/score/marks" || SkipKey != "hook/score/skip" {
		t.Errorf("default keys %s %s", MarksKey, SkipKey)
	}
}
