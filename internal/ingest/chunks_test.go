// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// An embed round writes each vector to the chunks table (one row per exchange and per kv note, Decode equal to what TEI
// gave), a server start loads them back from that table and answers by them, and no chromem directory is made.
func TestEmbedWritesChunks(t *testing.T) {
	dir, p, in := setup(t)
	ctx := context.Background()
	appendTo(t, p, human("u1", "pirma")+reply("a1", "viena"))
	if err := in.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Store.KVWrite(ctx, "p", map[string]string{"rule/a": "RULE a"}, nil); err != nil {
		t.Fatal(err)
	}
	ex, err := in.Store.PendingEmbeds(ctx, 10, time.Time{})
	if err != nil || len(ex) != 1 {
		t.Fatalf("pending exchanges %v %v", ex, err)
	}
	kv, err := in.Store.KVPending(ctx, 10)
	if err != nil || len(kv) != 1 {
		t.Fatalf("pending notes %v %v", kv, err)
	}
	// a note gets one vector, an exchange another, so each kind's row is told apart by its content
	vecOf := func(text string) []float32 {
		if strings.HasPrefix(text, "rule/a") {
			return []float32{0, 1}
		}
		return []float32{1, 0}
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
	in.TEI, in.Vec, in.KVVec = tei.New(srv.URL, srv.URL), vector.New(), vector.New()
	if err := in.Embed(ctx, true); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		kind   string
		parent int64
		want   []float32
	}{{store.ChunkExchange, ex[0].ID, []float32{1, 0}}, {store.ChunkKV, kv[0].ID, []float32{0, 1}}} {
		var parents []int64
		err := in.Store.EachChunk(ctx, c.kind, func(parent int64, blob []byte) error {
			parents = append(parents, parent)
			v, err := vector.Decode(blob)
			if err != nil {
				return err
			}
			if !slices.Equal(v, c.want) {
				t.Errorf("%s %d: vector %v, TEI gave %v", c.kind, parent, v, c.want)
			}
			return nil
		})
		if err != nil || !slices.Equal(parents, []int64{c.parent}) {
			t.Fatalf("%s chunks: parents %v, want [%d]: %v", c.kind, parents, c.parent, err)
		}
		out, err := vector.Load(ctx, vector.LoadIn{Rows: in.Store, Kind: c.kind, Legacy: filepath.Join(dir, "vectors")})
		if err != nil || out.Chunks != 1 || out.Legacy != 0 {
			t.Fatalf("%s load: chunks %d legacy %d: %v", c.kind, out.Chunks, out.Legacy, err)
		}
		hits, err := out.Index.Query(ctx, c.want, 1)
		if err != nil || len(hits) != 1 || hits[0].ID != c.parent {
			t.Fatalf("%s query after load: %v %v", c.kind, hits, err)
		}
	}
	for _, sub := range []string{"vectors", "kv-vectors"} {
		if _, err := os.Stat(filepath.Join(dir, sub)); !os.IsNotExist(err) {
			t.Fatalf("a chromem dir %s was made: %v", sub, err)
		}
	}
}
