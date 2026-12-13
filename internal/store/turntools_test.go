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

// TurnTools reads one session's tool rows since its last prompt row; made-up sessions and tools.
func TestTurnToolsReadsTheCallsSinceTheSessionsLastPrompt(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	add := func(session, event, tool string) {
		t.Helper()
		if _, err := st.AddEvent(ctx, Event{Time: at, Event: event, Session: session, Tool: tool}); err != nil {
			t.Fatal(err)
		}
	}
	got := func(session string) TurnToolsOut {
		t.Helper()
		out, err := st.TurnTools(ctx, TurnToolsIn{Session: session})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	add("s1", "PreToolUse", "Bash")
	if out := got("s1"); out.HasPrompt || out.Tools != nil {
		t.Fatalf("no prompt row: no turn here: %+v", out)
	}
	add("s1", "UserPromptSubmit", "")
	add("s1", "PreToolUse", "mcp__tracker__get")
	add("s1", "UserPromptSubmit", "")
	add("s1", "PreToolUse", "Edit")
	add("s2", "PreToolUse", "Write")
	add("s1", "PostToolUse", "Read")
	add("s1", "HookOn", "stop/x")
	add("s1", "PermissionDenied", "Bash")
	if out := got("s1"); !out.HasPrompt || !slices.Equal(out.Tools, []string{"Edit", "Read", "Bash"}) {
		t.Fatalf("the calls after the last prompt, this session's, tool rows only: %+v", out)
	}
	if out := got("s2"); out.HasPrompt {
		t.Fatalf("another session's prompt is not this one's: %+v", out)
	}
}
