// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// TestVecWarnUntilFixed: the doctor check "vectors in SQLite" is ok on a data dir without chromem vectors, WARNs (a
// doctorWarn naming both kinds and the command) on one whose chromem directories hold vectors not yet copied, and is ok
// again, with the row counts per kind, after doctor --fix.
func TestVecWarnUntilFixed(t *testing.T) {
	ctx := context.Background()
	empty := t.TempDir()
	if detail, err := vectorsCheck(ctx, empty); err != nil || detail != "exchange 0, kv 0 in chunks" {
		t.Fatalf("empty data dir: %q %v, want ok with 0 rows each", detail, err)
	}
	dir := t.TempDir()
	vecFixture(t, dir)
	_, err := vectorsCheck(ctx, dir)
	var warn doctorWarn
	if !errors.As(err, &warn) {
		t.Fatalf("before the fix: %v, want a doctorWarn", err)
	}
	for _, w := range []string{"vectors not in SQLite: run chatlog doctor --fix", "exchange", "kv"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("warn %q lacks %q", err, w)
		}
	}
	in := vecFixIn{DataDir: dir, Socket: filepath.Join(testenv.SockDir(t), "none.sock"), Out: &bytes.Buffer{}}
	if _, err := vecFix(ctx, in); err != nil {
		t.Fatal(err)
	}
	if detail, err := vectorsCheck(ctx, dir); err != nil || detail != "exchange 5, kv 3 in chunks" {
		t.Fatalf("after the fix: %q %v, want ok: exchange 5, kv 3 in chunks", detail, err)
	}
}
