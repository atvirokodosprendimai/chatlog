// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package score

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The script's own selftest cases.
func TestCountSkipsMachineLinesAndFindsTheMarks(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  CountOut
	}{
		{[]string{"fleet tick: run x", "ok darom", "nematau cia datastore", "tai ka cia :D", "vel tu /tmp", "paleisk eurlex", "", "velnias"}, CountOut{6, 3}},
		{[]string{"kodel neklausei", "kodėl taip"}, CountOut{2, 1}},
		{[]string{"Kodėl ne taip", "VĖL", "SYSTEM NOTIFICATION: x", "<task-notification>done"}, CountOut{2, 2}},
	} {
		if got := Count(CountIn{Lines: c.lines, Marks: DefaultMarks, Skip: DefaultSkip}); got != c.want {
			t.Errorf("%q: %+v, want %+v", c.lines, got, c.want)
		}
	}
	if r := (CountOut{3, 2}).Rate(); r != "0.67" {
		t.Errorf("rate %s", r)
	}
	if r := (CountOut{}).Rate(); r != "0.00" {
		t.Errorf("rate of nothing %s", r)
	}
}

func TestSessionReadsTheRecordAndTheMarksFromTheNotes(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	var rows []store.Row
	for i, w := range []string{"ok darom", "darom\ndar", "nematau", "fleet tick: x"} {
		u := string(rune('a' + i))
		rows = append(rows, store.Row{UUID: u, Session: "s1abcdefgh", Source: "f", Time: at.Add(time.Duration(i) * time.Minute), End: at, Project: "p", Words: w, Sha: u, Text: w})
	}
	rows = append(rows, store.Row{UUID: "other", Session: "s2", Source: "f", Time: at, End: at, Project: "p", Words: "nematau", Sha: "o", Text: "x"})
	if err := s.Apply(ctx, "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 23, 30, 0, 0, time.FixedZone("EET", 2*3600)) // 21:30 UTC: the date is UTC's
	out, err := Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if out.Line() != "session=s1abcdefgh prompts=3 corrections=1 rate=0.33" {
		t.Fatalf("the default marks: %s", out.Line())
	}
	if want := "score/2026-11-29/s1abcdef = 2026-11-29 M prompts 3, corrections 1 (rate 0.33) by chatlog score; marks: :D vel kartojasi pamir nematau 'ar tikrai' 'kodel ne' mokykis sakiau"; out.KVLine() != want {
		t.Fatalf("kv line:\n%s\nwant\n%s", out.KVLine(), want)
	}
	if _, err := s.KVWrite(ctx, store.GlobalProject, map[string]string{MarksKey: "darom"}, nil); err != nil {
		t.Fatal(err)
	}
	if out, err = Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now}); err != nil || out.Line() != "session=s1abcdefgh prompts=3 corrections=2 rate=0.67" {
		t.Fatalf("the marks of the notes replace the default: %s %v", out.Line(), err)
	}
	if want := "score/2026-11-29/s1abcdef = 2026-11-29 M prompts 3, corrections 2 (rate 0.67) by chatlog score; marks: global/" + MarksKey; out.KVLine() != want {
		t.Fatalf("kv line names the marks it used: %s", out.KVLine())
	}
	if _, err := s.KVWrite(ctx, store.GlobalProject, map[string]string{SkipKey: "^ok "}, nil); err != nil {
		t.Fatal(err)
	}
	if out, _ = Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now}); out.Line() != "session=s1abcdefgh prompts=3 corrections=1 rate=0.33" {
		t.Fatalf("the skip of the notes replaces the default (the fleet tick counts now): %s", out.Line())
	}
	if _, err := s.KVWrite(ctx, store.GlobalProject, map[string]string{MarksKey: "("}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Session(ctx, SessionIn{Store: s, Session: "s1abcdefgh", Now: now}); err == nil {
		t.Fatal("marks that do not compile must be an error, not a silent default")
	}
	if _, err := Session(ctx, SessionIn{Store: s, Now: now}); err == nil {
		t.Fatal("no session must be refused: an empty one would read every exchange")
	}
}
