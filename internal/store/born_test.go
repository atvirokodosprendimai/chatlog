// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import "testing"

// A session's start is the source of its earliest SessionStart row, of that session only; none is "" (made-up sessions).
func TestSessionBornIsTheEarliestSessionStartOfOneSession(t *testing.T) {
	s := open(t)
	for _, e := range []Event{
		{Event: "UserPromptSubmit", Session: "a", Input: "hello"},
		{Event: "SessionStart", Session: "a", Input: "clear"},
		{Event: "SessionStart", Session: "a", Input: "compact"},
		{Event: "SessionStart", Session: "b", Input: "startup"},
	} {
		if _, err := s.AddEvent(testCtx, e); err != nil {
			t.Fatal(err)
		}
	}
	for session, want := range map[string]string{"a": "clear", "b": "startup", "c": "", "": ""} {
		got, err := s.SessionBorn(testCtx, SessionBornIn{Session: session})
		if err != nil || got.Source != want {
			t.Errorf("session %q: %+v %v, want source %q", session, got, err, want)
		}
	}
}
