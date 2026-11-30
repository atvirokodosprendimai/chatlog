// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func TestScoreCommand(t *testing.T) {
	dir, st := ownStore(t)
	at := time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)
	var rows []store.Row
	for i, w := range []string{"nematau", "ok", "fleet tick: x"} {
		u := string(rune('a' + i))
		rows = append(rows, store.Row{UUID: u, Session: "abcdefghij", Source: "f", Time: at.Add(time.Duration(i) * time.Minute), End: at, Project: "p", Words: w, Sha: u, Text: w})
	}
	if err := st.Apply(context.Background(), "f", rows, store.Cursor{}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	c := scoreCmdWith(func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) })
	if out, err := runOwn(t, dir, c, "score", "abcdefghij"); err != nil || out != "session=abcdefghij prompts=2 corrections=1 rate=0.50\n" {
		t.Fatalf("%v\n%q", err, out)
	}
	want := "session=abcdefghij prompts=2 corrections=1 rate=0.50\n" +
		"score/2026-11-29/abcdefgh = 2026-11-29 M prompts 2, corrections 1 (rate 0.50) by chatlog score; marks: :D vel kartojasi pamir nematau 'ar tikrai' 'kodel ne' mokykis sakiau\n"
	if out, err := runOwn(t, dir, c, "score", "abcdefghij", "--kv"); err != nil || out != want {
		t.Fatalf("--kv after the session, as the script took it: %v\n%q", err, out)
	}
	if out, err := runOwn(t, dir, c, "score"); err == nil {
		t.Fatalf("no session must be refused:\n%s", out)
	}
}
