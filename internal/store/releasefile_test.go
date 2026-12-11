// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testdata/modernc-store.db was written by the build before the driver change (modernc.org/sqlite): two notes (one
// rewritten), one deleted, a link and one exchange. This build opens a copy and reads it the same: the same file format,
// the same triggers and both full-text indexes, whichever driver wrote it.
func TestAFileWrittenByThePreviousDriverReadsTheSame(t *testing.T) {
	ctx := context.Background()
	b, err := os.ReadFile("testdata/modernc-store.db")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "chatlog.db")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	got, err := st.KVRead(ctx, "p", []string{"fact/wombat", "rule/quokka", "known/old"}, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"fact/wombat": "the wombat rule holds", "rule/quokka": "quokkas first, always"}
	if len(got) != len(want) {
		t.Fatalf("notes read: %+v, want %v", got, want)
	}
	for _, e := range got {
		if want[e.Key] != e.Value {
			t.Errorf("%s = %q, want %q", e.Key, e.Value, want[e.Key])
		}
	}

	found, err := st.KVFind(ctx, KVFindIn{Project: "p", Query: "wombat"})
	if err != nil || len(found) != 1 || found[0].Key != "fact/wombat" {
		t.Fatalf("kv_fts of the old file: %+v %v", found, err)
	}

	ids, err := st.FTS(ctx, "quokkafile", 10, Filter{})
	if err != nil || len(ids) != 1 {
		t.Fatalf("exchange fts of the old file: %v %v", ids, err)
	}
	row, err := st.Get(ctx, ids[0])
	if err != nil || row.UUID != "u-1" || row.Answer != "the deploy keys list" || !row.Time.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("exchange of the old file: %+v %v", row, err)
	}

	out, _, err := st.KVEdges(ctx, "p", []string{"rule/quokka"}, time.Time{})
	if err != nil || len(out["rule/quokka"]) != 1 || out["rule/quokka"][0].O != "fact/wombat" {
		t.Fatalf("link of the old file: %+v %v", out, err)
	}

	// and a write by this build lands beside the old rows, found by its words through the triggers the old build made
	if _, err := st.KVWrite(ctx, "p", map[string]string{"fact/numbat": "the numbat rule"}, nil); err != nil {
		t.Fatal(err)
	}
	if found, err := st.KVFind(ctx, KVFindIn{Project: "p", Query: "numbat"}); err != nil || len(found) != 1 {
		t.Fatalf("a new note in the old file: %+v %v", found, err)
	}
}
