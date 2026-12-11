// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// A vector the server makes lands once in chunks (a second embed round adds no row), and a search reads it back from
// chunks through vec1: the in-memory index is then told another vector for the same note, and the answer still scores
// the note at cosine 1, which only the chunk gives.
func TestAnEmbeddedVectorLandsOnceInChunksAndTheSearchReadsIt(t *testing.T) {
	_, p, in := setup(t)
	ctx := context.Background()
	appendTo(t, p, human("u1", "pirma")+reply("a1", "viena"))
	if err := in.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Store.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE a"}, nil); err != nil {
		t.Fatal(err)
	}
	kv, err := in.Store.KVPending(ctx, 10)
	if err != nil || len(kv) != 1 {
		t.Fatalf("pending notes %v %v", kv, err)
	}
	vecOf := func(text string) []float32 {
		if strings.Contains(text, "RULE") || strings.Contains(text, "rule") {
			return oneHot(1)
		}
		return oneHot(0)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Inputs []string `json:"inputs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out := make([][]float32, len(req.Inputs))
		for i, s := range req.Inputs {
			out[i] = vecOf(s)
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	client := tei.New(srv.URL, srv.URL)
	in.TEI, in.Vec, in.KVVec = client, vector.New(), vector.New()
	for round := 1; round <= 2; round++ {
		if err := in.Embed(ctx, true); err != nil {
			t.Fatalf("embed round %d: %v", round, err)
		}
	}
	for _, kind := range []string{store.ChunkExchange, store.ChunkKV} {
		if n, err := in.Store.ChunkCount(ctx, kind); err != nil || n != 1 {
			t.Fatalf("%s chunks after two rounds: %d %v, want 1", kind, n, err)
		}
	}

	other := vector.New() // the same note, another vector: a hit scored from it would be cosine 0
	if err := other.Add(ctx, kv[0].ID, oneHot(5)); err != nil {
		t.Fatal(err)
	}
	svc := &search.Service{Store: in.Store, Vec: in.Vec, KVVec: other, TEI: client}
	hits, err := svc.KVSearch(ctx, "*", "rule a", "", 5, false)
	if err != nil || len(hits) != 1 || hits[0].Key != "rule/a" || math.Abs(float64(hits[0].Score)-1) > 1e-4 {
		t.Fatalf("kv search: %+v %v, want rule/a at cosine 1 (its chunk), not 0 (the index in memory)", hits, err)
	}
	got, err := svc.Search(ctx, search.Request{Query: "pirma", Mode: search.ModeVector})
	if err != nil || len(got.Hits) != 1 {
		t.Fatalf("exchange search by meaning: %+v %v, want the one exchange", got.Hits, err)
	}
}
