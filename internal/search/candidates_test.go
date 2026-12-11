// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// oldKVSearch is the kv_search of before the chunks (search.go before this change), after the embed: every vector is
// asked for, every hit is read live, then the walk. The oracle the paged search is compared with.
func oldKVSearch(ctx context.Context, s *Service, project string, q []float32, prefix string, limit int, withDeleted bool) ([]KVHit, error) {
	hits, err := s.KVVec.Query(ctx, q, s.KVVec.Count())
	if err != nil {
		return nil, err
	}
	rids := make([]int64, len(hits))
	for i, h := range hits {
		rids[i] = h.ID
	}
	live, err := s.Store.KVLatestWith(ctx, project, rids, prefix, withDeleted)
	if err != nil {
		return nil, err
	}
	out, used := []KVHit{}, []KVHit{}
	for _, h := range hits {
		if e, ok := live[h.ID]; ok && e.Used {
			used = append(used, KVHit{KV: e, Score: h.Score})
		} else if ok && len(out) < limit {
			out = append(out, KVHit{KV: e, Score: h.Score})
		}
	}
	return append(out, used[:min(len(used), limit-len(out))]...), nil
}

// rankVec is the vector of a note whose value is r<NN>: its angle to the query (1, 0, 0) grows with NN, so a lower NN is
// nearer and no two notes tie. Any other value is far (NN 30).
func rankVec(text string) []float32 {
	n := 30
	if i := strings.LastIndex(text, ": r"); i >= 0 {
		if v, err := strconv.Atoi(text[i+3:]); err == nil {
			n = v
		}
	}
	a := float64(n) * 0.05
	return dim(float32(math.Cos(a)), float32(math.Sin(a)))
}

func hitsText(hits []KVHit) string {
	var b strings.Builder
	for _, h := range hits {
		fmt.Fprintf(&b, "%s@%s ", h.Key, h.Project)
	}
	return strings.TrimSpace(b.String())
}

func sameHits(a, b []KVHit) bool {
	if hitsText(a) != hitsText(b) || len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(float64(a[i].Score-b[i].Score)) > 1e-4 || a[i].Value != b[i].Value || a[i].Used != b[i].Used {
			return false
		}
	}
	return true
}

// Project B uses A; C is another project. The nearest vectors are old revisions of B's notes and C's and A's notes, so a
// first page of 2 holds no note of B's scope and the search must widen; the answers from chunks (page 2 and the default
// page) and from the chromem path equal the old search's on the same notes and vectors.
func TestKVSearchFromChunksAnswersAsTheOldPath(t *testing.T) {
	ctx := store.WithUses(context.Background())
	path := filepath.Join(t.TempDir(), "c.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for alias, key := range map[string]string{"A": "aaaa111" + strings.Repeat("0", 33), "B": "bbbb222" + strings.Repeat("0", 33), "C": "cccc333" + strings.Repeat("0", 33)} {
		if err := st.AddAlias(ctx, key, alias); err != nil {
			t.Fatal(err)
		}
	}
	vecs := map[int64][]float32{}
	for _, w := range []struct{ project, key, value string }{
		{"B", "b/k1", "r01"}, {"C", "c/k1", "r02"}, {"B", "b/k2", "r03"}, {"A", "a/k1", "r04"}, {"C", "c/k2", "r05"},
		{"B", "b/k1", "r06"}, {"C", "c/k3", "r07"}, {"B", "b/k1", "r08"}, {"A", "a/k2", "r09"}, {"C", "c/k4", "r10"},
		{"B", "global/g/k1", "r11"}, {"B", "b/k2", "r12"}, {"B", "b/k3", "r13"}, {"B", store.UsesKey, "A"},
	} {
		if _, err := st.KVWrite(ctx, w.project, map[string]string{w.key: w.value}, nil); err != nil {
			t.Fatal(err)
		}
		pending, err := st.KVPending(ctx, 100) // the row just written is live now; a later revision hides it
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pending {
			if _, ok := vecs[p.ID]; !ok {
				vecs[p.ID] = rankVec(p.Text)
			}
		}
	}
	if len(vecs) != 14 {
		t.Fatalf("%d vectors, want one per row: 14", len(vecs))
	}
	for rid := range vecs { // marked as an older binary marked them: in kv_vec, the vector only in chromem
		olderBinary(t, path, `INSERT INTO kv_vec(rid) VALUES(?)`, rid)
	}
	idx, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for rid, v := range vecs {
		if err := idx.Add(ctx, rid, v); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Store: st, KVVec: idx}
	q := dim(1, 0, 0)
	cases := []struct {
		prefix string
		limit  int
		want   string // the old answer, written out once so the oracle itself is checked
	}{
		{"", 3, "b/k1@[bbbb222] g/k1@global b/k2@[bbbb222]"},
		{"", 6, "b/k1@[bbbb222] g/k1@global b/k2@[bbbb222] b/k3@[bbbb222] uses@[bbbb222] a/k1@A"},
		{"", 20, "b/k1@[bbbb222] g/k1@global b/k2@[bbbb222] b/k3@[bbbb222] uses@[bbbb222] a/k1@A a/k2@A"},
		{"b/", 2, "b/k1@[bbbb222] b/k2@[bbbb222]"},
		{"global/", 1, "g/k1@global"},
	}
	old := make([][]KVHit, len(cases))
	for i, c := range cases {
		if old[i], err = oldKVSearch(ctx, s, "B", q, c.prefix, c.limit, false); err != nil {
			t.Fatal(err)
		}
		if hitsText(old[i]) != c.want {
			t.Fatalf("old %q limit %d: %q, want %q", c.prefix, c.limit, hitsText(old[i]), c.want)
		}
		got, err := s.kvSearch(ctx, kvSearchIn{project: "B", prefix: c.prefix, q: q, limit: c.limit, page: kvFirstPage(c.limit)})
		if err != nil || !sameHits(got, old[i]) {
			t.Fatalf("chromem path %q limit %d: %q, old %q (%v)", c.prefix, c.limit, hitsText(got), hitsText(old[i]), err)
		}
	}

	seedChunks(t, st, store.ChunkKV, vecs)
	first, err := st.NearChunks(ctx, store.NearChunksIn{Kind: store.ChunkKV, Query: q, K: 2})
	if err != nil || len(first) != 2 {
		t.Fatalf("first page: %+v %v", first, err)
	}
	live, err := st.KVLatestWith(ctx, "B", []int64{first[0].ParentID, first[1].ParentID}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 0 { // r01 is an old revision of b/k1, r02 is C's: nothing of B's scope, so the search widens
		t.Fatalf("the first page of 2 must hold no live note of B's scope: %+v", live)
	}
	for i, c := range cases {
		for _, page := range []int{2, kvFirstPage(c.limit)} {
			got, err := s.kvSearch(ctx, kvSearchIn{project: "B", prefix: c.prefix, q: q, limit: c.limit, page: page})
			if err != nil || !sameHits(got, old[i]) {
				t.Fatalf("chunks, page %d, %q limit %d: %q, old %q (%v)", page, c.prefix, c.limit, hitsText(got), hitsText(old[i]), err)
			}
		}
	}
	// chunks are the source once they hold kv vectors: without the chromem index the answer is the same
	s.KVVec = nil
	if got, err := s.kvSearch(ctx, kvSearchIn{project: "B", q: q, limit: 3, page: 2}); err != nil || !sameHits(got, old[0]) {
		t.Fatalf("chunks without chromem: %q %v", hitsText(got), err)
	}
}

// swapVec is fakeVec with apples and cars swapped: chunks that disagree with the chromem index, so a test sees which
// one ranked.
func swapVec(text string) []float32 {
	v := fakeVec(text)
	return dim(v[1], v[0], v[2])
}

func putSwapped(t *testing.T, s *Service) {
	t.Helper()
	ctx := context.Background()
	pending, err := s.Store.KVPending(ctx, 100)
	if err != nil || len(pending) == 0 {
		t.Fatalf("%d pending: %v", len(pending), err)
	}
	vecs := map[int64][]float32{}
	for _, p := range pending {
		vecs[p.ID] = swapVec(p.Text)
	}
	seedChunks(t, s.Store, store.ChunkKV, vecs)
}

// The rank and the near search take the kv vectors from chunks once it holds them, not from the chromem index.
func TestKVRankAndNearTakeTheChunksVectors(t *testing.T) {
	s, _, reached := rankFixture(t)
	if keys, _ := rank(t, s, KVRankIn{Reached: reached, Context: "apple"}); keys[0] != "fact/fruit" && keys[0] != "fact/fruit2" {
		t.Fatalf("chromem: an apple first: %v", keys)
	}
	putSwapped(t, s)
	if keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"}); keys[0] != "fact/vehicle" || out.RankedBy != RankedByEmbed {
		t.Fatalf("chunks: the car (an apple in chunks) first, by embed: %v %+v", keys, out)
	}

	n, _ := nearFixture(t)
	putSwapped(t, n)
	out, err := n.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"fact/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}}})
	if err != nil || out.By != RankedByEmbed {
		t.Fatalf("near: %+v %v", out, err)
	}
	near := out.Near["rule/new"]
	if len(near) == 0 || math.Abs(near[0].Score-1) > 1e-4 || !strings.Contains(near[0].Value, "car") {
		t.Fatalf("near from chunks: a car note at cosine 1 (chromem says 0): %+v", near)
	}
}

// The exchange search takes its candidates from chunks when no chromem index is open and chunks holds exchange vectors:
// an exchange without a chunk is not found by meaning. A chromem index that holds more exchanges than chunks answers
// in its place, so the exchange with no chunk is found again (a chunks table filled in part hides nothing).
func TestSearchByMeaningTakesExchangeChunks(t *testing.T) {
	svc := seeded(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Inputs []string `json:"inputs"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		out := make([][]float32, len(req.Inputs))
		for i := range out {
			out[i] = dim(1, 0)
		}
		json.NewEncoder(w).Encode(out)
	}))
	defer fake.Close()
	svc.TEI = tei.New(fake.URL, fake.URL)
	ctx := context.Background()
	seedChunks(t, svc.Store, store.ChunkExchange, map[int64][]float32{1: dim(1, 0), 2: dim(1, 0.1), 3: dim(1, 0.2)})
	got, err := svc.Search(ctx, Request{Query: "zebra", Mode: ModeVector})
	if err != nil || uuids(got) != "a,b,m" || len(got.Degraded) != 0 {
		t.Fatalf("exchanges 1-3 have chunks, 4 (z) none: %q %v %v", uuids(got), got.Degraded, err)
	}
	idx, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 4; id++ {
		if err := idx.Add(ctx, id, dim(1, float32(id)*0.1)); err != nil {
			t.Fatal(err)
		}
	}
	svc.Vec = idx
	got, err = svc.Search(ctx, Request{Query: "zebra", Mode: ModeVector})
	if err != nil || uuids(got) != "a,b,m,z" || len(got.Degraded) != 0 {
		t.Fatalf("chromem holds 4 exchanges, chunks 3: chromem answers, z included: %q %v %v", uuids(got), got.Degraded, err)
	}
}

// kvStore writes n notes k000.. (note i in project proj(i)) and gives note i the vector vf(i), zero-padded to vector.Dim,
// in a chromem index. The notes chunkIf picks are marked embedded through the store (their vector in chunks, as this
// version writes it); the others as an older binary marked them: a kv_vec row and no chunk.
func kvStore(t *testing.T, n int, proj func(i int) string, vf func(i int) []float32, chunkIf func(i int) bool) (*Service, context.Context) {
	t.Helper()
	return kvStoreAt(t, filepath.Join(t.TempDir(), "c.db"), n, proj, vf, chunkIf)
}

// kvStoreAt is kvStore on the store file at path.
func kvStoreAt(t *testing.T, path string, n int, proj func(i int) string, vf func(i int) []float32, chunkIf func(i int) bool) (*Service, context.Context) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	idx, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if _, err := st.KVWrite(ctx, proj(i), map[string]string{fmt.Sprintf("k%03d", i): "v"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := st.KVPending(ctx, 5000)
	if err != nil || len(pending) != n {
		t.Fatalf("%d pending %v", len(pending), err)
	}
	var marked []store.Pending
	for i, p := range pending {
		v := dim(vf(i)...)
		if err := idx.Add(ctx, p.ID, v); err != nil {
			t.Fatal(err)
		}
		if !chunkIf(i) {
			olderBinary(t, path, `INSERT INTO kv_vec(rid) VALUES(?)`, p.ID)
			continue
		}
		if p.Vec, err = vector.Encode(v); err != nil {
			t.Fatal(err)
		}
		marked = append(marked, p)
	}
	if err := st.KVMarkEmbedded(ctx, marked); err != nil { // as the server records each vector it adds
		t.Fatal(err)
	}
	return &Service{Store: st, KVVec: idx}, ctx
}

func inP(int) string { return "P" }

// dim is xs zero-padded to vector.Dim floats, the one length chatlog keeps: the cosine of two padded vectors is that of
// the short ones.
func dim(xs ...float32) []float32 {
	v := make([]float32, vector.Dim)
	copy(v, xs)
	return v
}

// seedChunks writes vecs (parent id -> vector) as chunks of kind through the store's one writer (CopyChunks).
func seedChunks(t *testing.T, st *store.Store, kind string, vecs map[int64][]float32) {
	t.Helper()
	var items []store.Chunk
	for id, v := range vecs {
		b, err := vector.Encode(v)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, store.Chunk{Parent: id, Vec: b})
	}
	if _, err := st.CopyChunks(context.Background(), store.CopyIn{Kind: kind, Items: items}); err != nil {
		t.Fatal(err)
	}
}

// olderBinary runs one statement on the store file at path through a connection of its own, leaving the file as a
// binary from before this version could have: a kv_vec row with no chunk, a chunk of another model's length. The
// store's own writer makes neither.
func olderBinary(t *testing.T, path, q string, args ...any) {
	t.Helper()
	db, err := sqldb.Open(sqldb.OpenIn{Path: path, Busy: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// Every note has a chromem vector, only half a chunk (chunks being filled): chromem answers, every note is found, as
// the old path finds them.
func TestKVSearchTakesChromemWhileChunksIsPartial(t *testing.T) {
	s, ctx := kvStore(t, 10, inP, func(i int) []float32 { return []float32{1, float32(i) * 0.1, 0} }, func(i int) bool { return i%2 == 0 })
	q := dim(1, 0, 0)
	old, err := oldKVSearch(ctx, s, "P", q, "", 10, false)
	if err != nil || len(old) != 10 {
		t.Fatalf("old: %q %v", hitsText(old), err)
	}
	got, err := s.kvSearch(ctx, kvSearchIn{project: "P", q: q, limit: 10, page: kvFirstPage(10)})
	if err != nil || !sameHits(got, old) {
		t.Fatalf("chunks hold 5 of 10: %q, old %q (%v)", hitsText(got), hitsText(old), err)
	}
}

// A project whose own and global notes are fewer than the limit (two of Q's among 198 of P's) reads the whole ranking
// in at most three asks (first page, x4, every vector), not one per x4 up to the store's size; the answer is the old one.
func TestKVSearchShortProjectAsksAtMostThreeTimes(t *testing.T) {
	const n = 200
	short := func(i int) bool { return i >= n-2 }
	s, ctx := kvStore(t, n, func(i int) string {
		if short(i) {
			return "Q"
		}
		return "P"
	}, func(i int) []float32 {
		if short(i) {
			return []float32{float32(i-n+3) * 0.1, 1, 0} // no tie: chromem orders ties at random
		}
		return []float32{1, float32(i) * 0.001, 0}
	}, func(int) bool { return true })
	q := dim(1, 0, 0)
	old, err := oldKVSearch(ctx, s, "Q", q, "", 10, false)
	if err != nil || len(old) != 2 {
		t.Fatalf("old: %q %v", hitsText(old), err)
	}
	asks := 0
	got, err := s.kvPages(ctx, kvSearchIn{project: "Q", q: q, limit: 10, page: 1}, func(k int) ([]vector.Hit, bool, error) {
		asks++
		return s.kvCandidates(ctx, q, k, true)
	})
	if err != nil || !sameHits(got, old) || asks > 3 {
		t.Fatalf("%d asks, want at most 3: %q, old %q (%v)", asks, hitsText(got), hitsText(old), err)
	}
}

// A revision written between two pages: page 1 holds the old row of p's k live, page 2 the new row (and q's k, another
// note). The first hit of each (project, key) is kept, own and used alike.
func TestKVTakeKeepsTheFirstHitOfEachKey(t *testing.T) {
	var tk kvTake
	tk = tk.add([]vector.Hit{{ID: 1, Score: 0.9}, {ID: 4, Score: 0.85}}, map[int64]store.KV{
		1: {Key: "k", Project: "p", Value: "old"}, 4: {Key: "u", Project: "a", Value: "old", Used: true}}, 5)
	tk = tk.add([]vector.Hit{{ID: 2, Score: 0.8}, {ID: 3, Score: 0.7}, {ID: 5, Score: 0.6}}, map[int64]store.KV{
		2: {Key: "k", Project: "p", Value: "new"}, 3: {Key: "k", Project: "q", Value: "v"}, 5: {Key: "u", Project: "a", Value: "new", Used: true}}, 5)
	got := tk.answer(5)
	if hitsText(got) != "k@p k@q u@a" || got[0].Value != "old" || got[2].Value != "old" {
		t.Fatalf("the first hit of each key: %q %+v", hitsText(got), got)
	}
}

// With no chromem index open, the rank and the near search answer from the kv chunks by embed, not "no vector index".
func TestKVRankAndNearAnswerFromChunksWithoutAChromemIndex(t *testing.T) {
	s, _, reached := rankFixture(t)
	putSwapped(t, s)
	s.KVVec = nil
	if keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"}); keys[0] != "fact/vehicle" || out.RankedBy != RankedByEmbed {
		t.Fatalf("rank from chunks: the car (an apple in chunks) first, by embed: %v %+v", keys, out)
	}

	n, _ := nearFixture(t)
	putSwapped(t, n)
	n.KVVec = nil
	out, err := n.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"fact/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}}})
	if err != nil || out.By != RankedByEmbed {
		t.Fatalf("near from chunks: %+v %v", out, err)
	}
	if near := out.Near["rule/new"]; len(near) == 0 || !strings.Contains(near[0].Value, "car") {
		t.Fatalf("near from chunks: a car note first: %+v", near)
	}
}

// The page sizes and the answer at their edges: a first page for a huge limit is every vector, not an overflow; an
// answer for a limit <= 0 is empty, not a panic; a page <= 0 reads kvPageMin first, not nothing.
func TestKVSearchClampsItsSizes(t *testing.T) {
	for _, limit := range []int{math.MaxInt, math.MaxInt/kvPagePerHit + 1} {
		if got := kvFirstPage(limit); got != allVectors {
			t.Errorf("kvFirstPage(%d) = %d, want every vector", limit, got)
		}
	}
	if got := kvFirstPage(0); got != kvPageMin {
		t.Errorf("kvFirstPage(0) = %d, want %d", got, kvPageMin)
	}
	tk := kvTake{used: []KVHit{{KV: store.KV{Key: "u", Project: "a", Used: true}}}}
	for _, limit := range []int{0, -1} {
		if got := tk.answer(limit); got == nil || len(got) != 0 {
			t.Errorf("answer(%d) = %+v, want empty", limit, got)
		}
	}
	s, ctx := kvStore(t, 10, inP, func(i int) []float32 { return []float32{1, float32(i) * 0.1, 0} }, func(int) bool { return true })
	q := dim(1, 0, 0)
	old, err := oldKVSearch(ctx, s, "P", q, "", 3, false)
	if err != nil || len(old) != 3 {
		t.Fatalf("old: %q %v", hitsText(old), err)
	}
	for _, page := range []int{0, -5} {
		if got, err := s.kvSearch(ctx, kvSearchIn{project: "P", q: q, limit: 3, page: page}); err != nil || !sameHits(got, old) {
			t.Errorf("page %d: %q, old %q (%v)", page, hitsText(got), hitsText(old), err)
		}
	}
}

// A store with no vectors yet (no chunk of the kind, no chromem index open) says what is missing and what to do.
func TestNoVectorsSaysWhatIsMissingAndWhatToDo(t *testing.T) {
	s, ctx := kvStore(t, 1, inP, func(int) []float32 { return []float32{1, 0, 0} }, func(int) bool { return false })
	s.KVVec = nil
	_, err := s.kvSearch(ctx, kvSearchIn{project: "P", q: dim(1, 0, 0), limit: 3, page: 3})
	if err == nil || !strings.Contains(err.Error(), "no vectors yet: chunks holds none of kind kv") || !strings.Contains(err.Error(), "run chatlog doctor") {
		t.Fatalf("want what is missing and what to do: %v", err)
	}
}

// Chunks as many as the chromem vectors, but not the same set: nine notes plus one row of no note. The tenth note has
// only a chromem vector, so chromem answers and the tenth note is found, as the old path finds it.
func TestKVSearchTakesChromemWhenChunksCountsMatchButTheSetDiffers(t *testing.T) {
	s, ctx := kvStore(t, 10, inP, func(i int) []float32 { return []float32{1, float32(i) * 0.1, 0} }, func(i int) bool { return i != 9 })
	seedChunks(t, s.Store, store.ChunkKV, map[int64][]float32{99999: dim(1, 5, 0)})
	q := dim(1, 0, 0)
	old, err := oldKVSearch(ctx, s, "P", q, "", 10, false)
	if err != nil || len(old) != 10 {
		t.Fatalf("old path: %q %v", hitsText(old), err)
	}
	got, err := s.kvSearch(ctx, kvSearchIn{project: "P", q: q, limit: 10, page: kvFirstPage(10)})
	if err != nil || !sameHits(got, old) {
		t.Fatalf("new %q, old %q (%v)", hitsText(got), hitsText(old), err)
	}
}

// Chunks of another length than the query (vectors of another model: rows the store's writer refuses, put in here as an
// older binary could have left them) do not cover the kind: they are never a hit, so chromem answers rather than an
// empty success.
func TestKVSearchTakesChromemWhenChunksHoldAnotherLength(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	s, ctx := kvStoreAt(t, path, 10, inP, func(i int) []float32 { return []float32{1, float32(i) * 0.1, 0} }, func(int) bool { return false })
	for i := int64(1); i <= 12; i++ {
		olderBinary(t, path, `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, ?, ?)`, i, store.ChunkKV, make([]byte, 16))
	}
	q := dim(1, 0, 0)
	old, err := oldKVSearch(ctx, s, "P", q, "", 10, false)
	if err != nil || len(old) != 10 {
		t.Fatalf("old path: %q %v", hitsText(old), err)
	}
	got, err := s.kvSearch(ctx, kvSearchIn{project: "P", q: q, limit: 10, page: kvFirstPage(10)})
	if err != nil || !sameHits(got, old) {
		t.Fatalf("new %q, old %q (%v)", hitsText(got), hitsText(old), err)
	}
}

// A query of another length than chatlog keeps (an embedder answering with another model) over chunks of that same
// length, as an older binary could have left them: with a chromem index open, chromem answers (it holds what that
// model made), never an empty success from chunks; with none open, the search is refused, naming the length.
func TestKVSearchOfAnotherLengthNeverAnswersEmptyFromChunks(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "c.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	idx, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := st.KVWrite(ctx, "P", map[string]string{fmt.Sprintf("k%03d", i): "v"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	pending, err := st.KVPending(ctx, 100)
	if err != nil || len(pending) != 5 {
		t.Fatalf("%d pending %v", len(pending), err)
	}
	for i, p := range pending {
		v := []float32{1, float32(i) * 0.1, 0, 0}
		if err := idx.Add(ctx, p.ID, v); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 4*len(v))
		for j, f := range v {
			binary.LittleEndian.PutUint32(b[4*j:], math.Float32bits(f))
		}
		olderBinary(t, path, `INSERT INTO kv_vec(rid) VALUES(?)`, p.ID)
		olderBinary(t, path, `INSERT INTO chunks(parent_id, kind, vec) VALUES(?, ?, ?)`, p.ID, store.ChunkKV, b)
	}
	s := &Service{Store: st, KVVec: idx}
	in := kvSearchIn{project: "P", q: []float32{1, 0, 0, 0}, limit: 10, page: kvFirstPage(10)}
	if got, err := s.kvSearch(ctx, in); err != nil || len(got) != 5 {
		t.Fatalf("chromem open: %q %v, want its 5 notes", hitsText(got), err)
	}
	s.KVVec = nil
	if got, err := s.kvSearch(ctx, in); err == nil || !strings.Contains(err.Error(), "4 floats") {
		t.Fatalf("no chromem open: %q %v, want refused, naming the length", hitsText(got), err)
	}
}
