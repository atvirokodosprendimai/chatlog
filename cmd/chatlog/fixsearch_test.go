// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// noteVec is note i's vector: 1024 floats whose cosine to queryVec falls as i grows, so no two notes tie.
func noteVec(i int) []float32 {
	v := make([]float32, vector.Dim)
	v[0], v[1] = float32(math.Cos(float64(i)*0.2)), float32(math.Sin(float64(i)*0.2))
	for j := 2; j < vector.Dim; j++ {
		v[j] = float32(math.Sin(float64(i*31+j))) * 0.01
	}
	return v
}

func queryVec() []float32 {
	v := make([]float32, vector.Dim)
	v[0] = 1
	return v
}

// A data dir as the binary before chunks left it (notes in chatlog.db marked embedded in kv_vec, their vectors only in
// kv-vectors/), searched as the server searches it (the index loaded at start, chromem the source), then doctor --fix,
// then the same search on a fresh start: the same notes in the same order at the same scores, now answered from chunks
// (an index in memory that holds other vectors for the same notes does not change the answer).
func TestDoctorFixThenSearchAnswersAsBefore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "chatlog.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	const n = 6
	for i := 0; i < n; i++ {
		if _, err := st.KVWrite(store.WithOwn(ctx, "p"), "p", map[string]string{fmt.Sprintf("fact/n%d", i): "note"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := st.KVPending(ctx, 100)
	if err != nil || len(pending) != n {
		t.Fatalf("%d pending %v", len(pending), err)
	}
	st.Close()
	old, err := vector.Open(legacyDir(dir, store.ChunkKV)) // the older binary's chromem dir
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sqldb.Open(sqldb.OpenIn{Path: db, Busy: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range pending {
		if err := old.Add(ctx, p.ID, noteVec(i)); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(`INSERT INTO kv_vec(rid) VALUES(?)`, p.ID); err != nil { // marked as that binary marked it
			t.Fatal(err)
		}
	}
	raw.Close()

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Inputs []string `json:"inputs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out := make([][]float32, len(req.Inputs))
		for i := range out {
			out[i] = queryVec()
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			t.Error(err)
		}
	}))
	defer fake.Close()
	client := tei.New(fake.URL, fake.URL)
	// one server start: the index as runServer loads it, and one kv_search
	searchOnce := func(swap bool) []search.KVHit {
		t.Helper()
		st, err := store.Open(db)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		l, err := vector.Load(ctx, vector.LoadIn{Rows: st, Kind: store.ChunkKV, Legacy: legacyDir(dir, store.ChunkKV)})
		if err != nil || l.Index.Count() != n {
			t.Fatalf("load: %d vectors (%d chunks, %d legacy) %v, want %d", l.Index.Count(), l.Chunks, l.Legacy, err, n)
		}
		idx := l.Index
		if swap {
			idx = vector.New()
			for i, p := range pending {
				if err := idx.Add(ctx, p.ID, noteVec(n-1-i)); err != nil {
					t.Fatal(err)
				}
			}
		}
		svc := &search.Service{Store: st, KVVec: idx, TEI: client}
		hits, err := svc.KVSearch(ctx, "*", "the query", "", 10, false)
		if err != nil || len(hits) != n {
			t.Fatalf("kv search: %d hits %v, want %d", len(hits), err, n)
		}
		return hits
	}
	before := searchOnce(false)

	var out bytes.Buffer
	if _, err := vecFix(ctx, fixIn(t, dir, &out)); err != nil {
		t.Fatalf("doctor --fix: %v\n%s", err, out.String())
	}
	after := searchOnce(true)
	for i := range before {
		if after[i].Key != before[i].Key || math.Abs(float64(after[i].Score-before[i].Score)) > 1e-4 {
			t.Fatalf("hit %d after --fix: %s %.5f, before %s %.5f (all after %+v)", i, after[i].Key, after[i].Score, before[i].Key, before[i].Score, after)
		}
	}
	if before[0].Key != "fact/n0" || before[n-1].Key != fmt.Sprintf("fact/n%d", n-1) {
		t.Fatalf("the old answer itself: %+v, want n0 first and n%d last", before, n-1)
	}
}
