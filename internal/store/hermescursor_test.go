// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"testing"
)

// A Hermes file is one file in the status, however many sessions it holds: each session's cursor is part of it.
func TestStatsCountsAHermesFileOnceNotItsSessions(t *testing.T) {
	ctx, s := context.Background(), open(t)
	for _, p := range []string{"/p/a.jsonl", "hermes:/h/state.db", "hermes:/h/state.db#s1", "hermes:/h/state.db#s2", "/p/odd#name.jsonl"} {
		if err := s.Apply(ctx, p, nil, Cursor{Offset: 1, ReadTo: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := s.Stats(ctx); err != nil || st.Files != 3 {
		t.Fatalf("files %d %v", st.Files, err)
	}
}
