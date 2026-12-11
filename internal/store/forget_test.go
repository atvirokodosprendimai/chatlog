// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"testing"
	"time"
)

func TestForgetSessionAndBefore(t *testing.T) {
	ctx, s := context.Background(), open(t)
	put(t, s, "p", 1, "one")   // session "s", 10:01
	put(t, s, "p", 5, "five")  // 10:05
	put(t, s, "q", 9, "other") // 10:09
	s.w.Exec(`UPDATE exchanges SET session='keep' WHERE uuid='q-9'`)
	for _, e := range []Event{
		{Time: time.Date(2026, 11, 2, 10, 2, 0, 0, time.UTC), Event: "Stop", Session: "s"},
		{Time: time.Date(2026, 11, 2, 10, 8, 0, 0, time.UTC), Event: "Stop", Session: "keep"},
	} {
		if _, err := s.AddEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := s.Export(ctx, "", func(r Row) error { n++; return nil }); err != nil || n != 3 {
		t.Fatalf("export saw %d: %v", n, err)
	}
	ids, evs, err := s.Forget(ctx, "", time.Date(2026, 11, 2, 10, 3, 0, 0, time.UTC))
	if err != nil || len(ids) != 1 || evs != 1 {
		t.Fatalf("before 10:03: %v %d %v", ids, evs, err)
	}
	ids, evs, err = s.Forget(ctx, "s", time.Time{})
	if err != nil || len(ids) != 1 || evs != 0 {
		t.Fatalf("session s: %v %d %v", ids, evs, err)
	}
	var texts []string
	s.Export(ctx, "", func(r Row) error { texts = append(texts, r.Text); return nil })
	if len(texts) != 1 || texts[0] != "other" {
		t.Fatalf("left %v", texts)
	}
	if hits, _ := s.FTS(ctx, "five", 10, Filter{}); len(hits) != 0 {
		t.Fatalf("full-text index still finds a forgotten exchange: %v", hits)
	}
	if left, _ := s.Events(ctx, "", 10); len(left) != 1 || left[0].Session != "keep" {
		t.Fatalf("events left %+v", left)
	}
}

// Forget deletes the chunks of the exchanges it removes: an exchange id is reused by the next import (no AUTOINCREMENT),
// and an orphan chunk would give the new exchange the old vector. Another exchange's chunk stays.
func TestForgetDeletesTheChunksOfTheExchangesRemoved(t *testing.T) {
	ctx, s := context.Background(), open(t)
	put(t, s, "p", 1, "gone") // session "s"
	put(t, s, "q", 9, "kept")
	s.w.Exec(`UPDATE exchanges SET session='keep' WHERE uuid='q-9'`)
	var gone, kept int64
	if err := s.r.QueryRow(`SELECT id FROM exchanges WHERE uuid='p-1'`).Scan(&gone); err != nil {
		t.Fatal(err)
	}
	if err := s.r.QueryRow(`SELECT id FROM exchanges WHERE uuid='q-9'`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if err := s.PutChunks(ctx, PutChunksIn{Kind: ChunkExchange, Chunks: []Chunk{{ParentID: gone, Vec: []float32{1, 0}}, {ParentID: kept, Vec: []float32{0, 1}}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Forget(ctx, "s", time.Time{}); err != nil {
		t.Fatal(err)
	}
	var left []int64
	rows, err := s.r.Query(`SELECT parent_id FROM chunks WHERE kind = ? ORDER BY parent_id`, ChunkExchange)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		left = append(left, id)
	}
	rows.Close()
	if len(left) != 1 || left[0] != kept {
		t.Fatalf("chunks left %v, want only %d (forgot %d)", left, kept, gone)
	}
}
