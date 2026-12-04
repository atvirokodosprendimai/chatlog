// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// fakeModels stands in for the embedder and the reranker: a text about apples points one way, about cars another, anything
// else a third; the reranker likes cars. It counts the calls, so a test sees that none was made.
type fakeModels struct {
	embedErr, rerankErr error
	embeds, reranks     int
	reranked            int // texts in the last rerank
}

func fakeVec(text string) []float32 {
	switch {
	case strings.Contains(text, "apple"):
		return []float32{1, 0, 0}
	case strings.Contains(text, "car"):
		return []float32{0, 1, 0}
	}
	return []float32{0, 0, 1}
}

func (f *fakeModels) Embed(_ context.Context, texts []string) ([][]float32, error) {
	f.embeds++
	if f.embedErr != nil {
		return nil, f.embedErr
	}
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = fakeVec(t)
	}
	return out, nil
}

func (f *fakeModels) Rerank(_ context.Context, _ string, texts []string) ([]float32, error) {
	f.reranks++
	f.reranked = len(texts)
	if f.rerankErr != nil {
		return nil, f.rerankErr
	}
	out := make([]float32, len(texts))
	for i, t := range texts {
		out[i] = 0.1
		if strings.Contains(t, "car") {
			out[i] = 0.9
		}
	}
	return out, nil
}

// rankFixture writes four notes and gives each its vector as the ingest would ("key: head" through the embedder).
func rankFixture(t *testing.T) (*Service, *fakeModels, []store.Reached) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	notes := map[string]string{"fact/other": "nothing here", "fact/vehicle": "a car engine", "fact/fruit2": "green apple", "fact/fruit": "apple pie"}
	if _, err := st.KVWrite(ctx, "p", notes, nil); err != nil {
		t.Fatal(err)
	}
	vec, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.KVPending(ctx, 10)
	if err != nil || len(pending) != 4 {
		t.Fatalf("%d pending: %v", len(pending), err)
	}
	for _, p := range pending {
		if err := vec.Add(ctx, p.ID, fakeVec(p.Text)); err != nil {
			t.Fatal(err)
		}
	}
	fake := &fakeModels{}
	reached := []store.Reached{ // the walk's order
		{Key: "fact/other", Head: notes["fact/other"], Depth: 2},
		{Key: "fact/vehicle", Head: notes["fact/vehicle"], Depth: 2},
		{Key: "fact/fruit2", Head: notes["fact/fruit2"], Depth: 3},
		{Key: "fact/fruit", Head: notes["fact/fruit"], Depth: 2},
	}
	return &Service{Store: st, KVVec: vec, Models: fake}, fake, reached
}

func rank(t *testing.T, s *Service, in KVRankIn) ([]string, KVRankOut) {
	t.Helper()
	in.Project = "p"
	out, err := s.KVRank(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range out.Reached {
		if r.Score == nil {
			t.Fatalf("%s has no score", r.Key)
		}
		keys = append(keys, r.Key)
	}
	return keys, out
}

// By meaning: the keys nearest the context first; equal scores by the shorter depth, then the walk's order.
func TestKVRankOrdersTheReachedKeysByTheContext(t *testing.T) {
	s, fake, reached := rankFixture(t)
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"})
	if want := []string{"fact/fruit", "fact/fruit2", "fact/other", "fact/vehicle"}; !slices.Equal(keys, want) || out.RankedBy != RankedByEmbed {
		t.Fatalf("%q by %s, want %q by embed", keys, out.RankedBy, want)
	}
	if fake.embeds != 1 || fake.reranks != 0 {
		t.Fatalf("one embed, no rerank: %+v", fake)
	}
	if *out.Reached[0].Score < 0.99 || *out.Reached[3].Score > 0.01 {
		t.Fatalf("cosine scores: %v %v", *out.Reached[0].Score, *out.Reached[3].Score)
	}
	if keys, _ := rank(t, s, KVRankIn{Reached: reached, Context: "apple", Limit: 2}); !slices.Equal(keys, []string{"fact/fruit", "fact/fruit2"}) {
		t.Fatalf("limit 2: %q", keys)
	}
}

// The embedder down: the context's words rank the keys instead, and the answer says so.
func TestKVRankFallsBackToWordsWhenTheEmbedderFails(t *testing.T) {
	s, fake, reached := rankFixture(t)
	fake.embedErr = errors.New("down")
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"})
	if out.RankedBy != RankedByFTS || !slices.Equal(slices.Sorted(slices.Values(keys[:2])), []string{"fact/fruit", "fact/fruit2"}) || !slices.Equal(keys[2:], []string{"fact/other", "fact/vehicle"}) {
		t.Fatalf("%q by %s", keys, out.RankedBy)
	}
	if *out.Reached[0].Score <= 0 || *out.Reached[3].Score != 0 {
		t.Fatalf("word scores: %v %v", *out.Reached[0].Score, *out.Reached[3].Score)
	}
}

// The reranker reorders the head of the list; when it fails the order by meaning stands, and the answer says which ranked.
func TestKVRankRerankOrdersTheHeadAndKeepsTheOrderOnError(t *testing.T) {
	s, fake, reached := rankFixture(t)
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple", Rerank: true})
	if keys[0] != "fact/vehicle" || out.RankedBy != RankedByRerank || fake.reranked != 4 || *out.Reached[0].Score < 0.89 {
		t.Fatalf("%q by %s, %d reranked", keys, out.RankedBy, fake.reranked)
	}
	fake.rerankErr = errors.New("down")
	keys, out = rank(t, s, KVRankIn{Reached: reached, Context: "apple", Rerank: true})
	if want := []string{"fact/fruit", "fact/fruit2", "fact/other", "fact/vehicle"}; !slices.Equal(keys, want) || out.RankedBy != RankedByEmbed {
		t.Fatalf("rerank error: %q by %s", keys, out.RankedBy)
	}
}

// Neither the embedder nor the index answering: the walk's order stands, every score 0, and the answer says nothing ranked.
func TestKVRankSaysNoneWhenNothingCanRank(t *testing.T) {
	s, fake, reached := rankFixture(t)
	fake.embedErr = errors.New("down")
	s.Store.Close()
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"})
	if out.RankedBy != RankedByNone || !slices.Equal(keys, []string{"fact/other", "fact/vehicle", "fact/fruit", "fact/fruit2"}) || *out.Reached[0].Score != 0 {
		t.Fatalf("%q by %s", keys, out.RankedBy)
	}
}

// The reranker judges only the best 50, however many were reached.
func TestKVRankRerankJudgesTheBest50(t *testing.T) {
	s, fake, _ := rankFixture(t)
	var many []store.Reached
	for i := range 60 {
		many = append(many, store.Reached{Key: "fact/n" + strconv.Itoa(i), Depth: 2})
	}
	if _, out := rank(t, s, KVRankIn{Reached: many, Context: "apple", Rerank: true, Limit: 60}); fake.reranked != 50 || len(out.Reached) != 60 {
		t.Fatalf("%d reranked, %d returned", fake.reranked, len(out.Reached))
	}
}
