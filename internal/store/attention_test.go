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

// AttentionRows reads one session's prompts, stops and failed or refused calls, the newest Limit, oldest first;
// made-up sessions and texts.
func TestAttentionRowsReadsTheSessionsEventRows(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	add := func(session, event, input, output string) {
		t.Helper()
		if _, err := st.AddEvent(ctx, Event{Time: at, Event: event, Session: session, Tool: "Bash", Input: input, Output: output}); err != nil {
			t.Fatal(err)
		}
	}
	got := func(session string, limit int) []Event {
		t.Helper()
		out, err := st.AttentionRows(ctx, AttentionRowsIn{Session: session, Limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		return out.Rows
	}
	if rows := got("s1", 0); rows != nil {
		t.Fatalf("an empty session has no rows: %+v", rows)
	}
	add("s1", "SessionStart", "", "a hook started")
	add("s1", "UserPromptSubmit", "first ask", "")
	add("s1", "PreToolUse", "ls", "plain listing")
	add("s2", "UserPromptSubmit", "other ask", "")
	add("s1", "PostToolUseFailure", "make", "[failed] exit 2")
	add("s1", "PermissionDenied", "rm", "[DENIED: classifier]")
	add("s2", "PreToolUse", "x", "[failed] other")
	add("s1", "PreToolUse", "cat f", "[refused by chatlog: use mrw]")
	add("s1", "Stop", "the answer", "")
	add("s1", "UserPromptSubmit", "second ask", "")
	want := []Event{
		{Event: "UserPromptSubmit", Input: "first ask"},
		{Event: "PostToolUseFailure", Input: "make", Output: "[failed] exit 2"},
		{Event: "PermissionDenied", Input: "rm", Output: "[DENIED: classifier]"},
		{Event: "PreToolUse", Input: "cat f", Output: "[refused by chatlog: use mrw]"},
		{Event: "Stop", Input: "the answer"},
		{Event: "UserPromptSubmit", Input: "second ask"},
	}
	if rows := got("s1", 0); !slices.Equal(rows, want) {
		t.Fatalf("this session's event rows, oldest first, plain call and SessionStart left out:\n got %+v\nwant %+v", rows, want)
	}
	if rows := got("s1", 2); !slices.Equal(rows, want[4:]) {
		t.Fatalf("the limit keeps the newest rows, oldest first:\n got %+v\nwant %+v", rows, want[4:])
	}
	want2 := []Event{{Event: "UserPromptSubmit", Input: "other ask"}, {Event: "PreToolUse", Input: "x", Output: "[failed] other"}}
	if rows := got("s2", 0); !slices.Equal(rows, want2) {
		t.Fatalf("another session's rows only its own:\n got %+v\nwant %+v", rows, want2)
	}
}
