// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// SessionTail reads one session's latest rows of the named events, oldest first; made-up sessions and tools.
func TestSessionTailReadsTheLatestNamedRowsOfOneSession(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	add := func(session, event, tool string) {
		t.Helper()
		if _, err := st.AddEvent(ctx, Event{Time: at, Event: event, Session: session, Tool: tool, Input: event + ":" + tool, Output: "out:" + event + ":" + tool}); err != nil {
			t.Fatal(err)
		}
	}
	tail := func(session string, limit int, events ...string) []Event {
		t.Helper()
		out, err := st.SessionTail(ctx, SessionTailIn{Session: session, Events: events, Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	inputs := func(rows []Event) []string {
		var got []string
		for _, e := range rows {
			got = append(got, e.Input)
		}
		return got
	}
	add("s1", "UserPromptSubmit", "")
	add("s1", "PreToolUse", "Bash")
	add("s2", "PreToolUse", "Write")
	add("s1", "HookOn", "stop/x")
	add("s1", "Stop", "")
	add("s1", "UserPromptSubmit", "")
	add("s1", "PostToolUse", "Read")
	add("s1", "SessionStart", "")

	all := []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "PermissionDenied", "Stop"}
	rows := tail("s1", 10, all...)
	if want := []string{"UserPromptSubmit:", "PreToolUse:Bash", "Stop:", "UserPromptSubmit:", "PostToolUse:Read"}; !slices.Equal(inputs(rows), want) {
		t.Fatalf("oldest first, only the named events, only this session's rows, a Stop row and prompt rows too: %v want %v", inputs(rows), want)
	}
	if rows[0].ID >= rows[1].ID || rows[1].Session != "s1" || rows[1].Tool != "Bash" || !rows[1].Time.Equal(at) {
		t.Fatalf("every column is read as Events reads it: %+v", rows[1])
	}
	if rows[1].Output != "" || rows[2].Output != "out:Stop:" {
		t.Fatalf("a tool row comes back with no output, a Stop row with its output: %q %q", rows[1].Output, rows[2].Output)
	}
	if got, want := inputs(tail("s1", 2, all...)), []string{"UserPromptSubmit:", "PostToolUse:Read"}; !slices.Equal(got, want) {
		t.Fatalf("the limit keeps the newest, still oldest first: %v want %v", got, want)
	}
	if got := tail("s1", 10, "Stop"); len(got) != 1 || got[0].Event != "Stop" {
		t.Fatalf("a Stop row alone: %+v", got)
	}
	if got := tail("s3", 10, all...); len(got) != 0 {
		t.Fatalf("a session with no rows: %+v", got)
	}
	if _, err := st.SessionTail(ctx, SessionTailIn{Session: "s1", Events: all, Limit: 0}); err == nil {
		t.Fatal("limit 0 is refused, never all")
	}
	if _, err := st.SessionTail(ctx, SessionTailIn{Session: "s1", Limit: 5}); err == nil {
		t.Fatal("no events is refused, never all")
	}
}
