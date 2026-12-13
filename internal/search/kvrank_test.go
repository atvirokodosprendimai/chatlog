// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// fakeModels stands in for the embedder and the reranker: a text about apples points one way, about cars another, anything
// else a third; the reranker likes cars. It counts the calls, so a test sees that none was made.
type fakeModels struct {
	embedErr, rerankErr error
	rerankNaN           bool
	embeds, reranks     int
	reranked            int // texts in the last rerank
}

func fakeVec(text string) []float32 {
	switch {
	case strings.Contains(text, "apple"):
		return dim(1, 0, 0)
	case strings.Contains(text, "car"):
		return dim(0, 1, 0)
	}
	return dim(0, 0, 1)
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
	if f.rerankErr != nil { // a full answer beside the error: the rank must heed the error, not only a short answer
		return make([]float32, len(texts)), f.rerankErr
	}
	if f.rerankNaN {
		out := make([]float32, len(texts))
		out[0] = float32(math.NaN())
		return out, nil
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
	if math.Abs(*out.Reached[0].Score-1) > 1e-6 || math.Abs(*out.Reached[3].Score) > 1e-6 {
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

// No limit: 20 at most, all when fewer were reached.
func TestKVRankCutsTo20ByDefault(t *testing.T) {
	s, _, reached := rankFixture(t)
	if keys, _ := rank(t, s, KVRankIn{Reached: reached, Context: "apple"}); len(keys) != 4 {
		t.Fatalf("4 reached: %q", keys)
	}
	var many []store.Reached
	for i := range KVRankLimit + 1 {
		many = append(many, store.Reached{Key: "fact/n" + strconv.Itoa(i), Depth: 2})
	}
	if keys, _ := rank(t, s, KVRankIn{Reached: many, Context: "apple"}); len(keys) != KVRankLimit {
		t.Fatalf("%d of %d", len(keys), KVRankLimit+1)
	}
}

// An index that holds no vector of the reached keys ranks nothing by meaning: the words rank, and rank_why says why.
func TestKVRankFallsBackToWordsWhenNoReachedKeyHasAVector(t *testing.T) {
	s, _, reached := rankFixture(t)
	empty, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.KVVec = empty
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"})
	if out.RankedBy != RankedByFTS || len(out.Why) != 1 || !strings.HasPrefix(out.Why[0], "embed: ") || !slices.Contains(keys[:2], "fact/fruit") {
		t.Fatalf("%q by %s why %q", keys, out.RankedBy, out.Why)
	}
}

// A reranker score that is not a number fails the rerank (JSON cannot carry it): the order by meaning stands.
func TestKVRankRerankThatIsNotANumberKeepsTheOrder(t *testing.T) {
	s, fake, reached := rankFixture(t)
	fake.rerankNaN = true
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple", Rerank: true})
	if out.RankedBy != RankedByEmbed || keys[0] != "fact/fruit" || len(out.Why) != 1 || !strings.HasPrefix(out.Why[0], "rerank: ") {
		t.Fatalf("%q by %s why %q", keys, out.RankedBy, out.Why)
	}
}

// A project's own note wins its key over a global note of the same key: its score is the project note's.
func TestKVRankScoresAProjectsOwnNoteOverAGlobalOne(t *testing.T) {
	s, _, _ := rankFixture(t)
	ctx := context.Background()
	if _, err := s.Store.KVWrite(ctx, "p", map[string]string{"fact/x": "car", "global/fact/x": "apple"}, nil); err != nil {
		t.Fatal(err)
	}
	pending, err := s.Store.KVPending(ctx, 10)
	if err != nil || len(pending) != 6 {
		t.Fatalf("%d pending: %v", len(pending), err)
	}
	for _, p := range pending {
		if err := s.KVVec.Add(ctx, p.ID, fakeVec(p.Text)); err != nil {
			t.Fatal(err)
		}
	}
	_, out := rank(t, s, KVRankIn{Reached: []store.Reached{{Key: "fact/x", Depth: 2}, {Key: "global/fact/x", Depth: 2}}, Context: "apple"})
	got := map[string]float64{}
	for _, r := range out.Reached {
		got[r.Key] = *r.Score
	}
	if math.Abs(got["fact/x"]) > 1e-6 || math.Abs(got["global/fact/x"]-1) > 1e-6 {
		t.Fatalf("project fact/x (car) 0, global/fact/x (apple) 1: %v", got)
	}
}

// An old key never outranks the key that replaced it: a superseded key that wins on score, or on the reranker's score, still
// lands below every current key, and rank_why says how many went down.
func TestKVRankPutsSupersededKeysBelowTheCurrentOnes(t *testing.T) {
	s, _, reached := rankFixture(t)
	reached[3].SupersededBy = []string{"fact/newer"} // fact/fruit: the best by meaning for "apple"
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple"})
	if want := []string{"fact/fruit2", "fact/other", "fact/vehicle", "fact/fruit"}; !slices.Equal(keys, want) || !slices.Contains(out.Why, "superseded: 1 ranked below the current keys") {
		t.Fatalf("%q why %q", keys, out.Why)
	}
	reached[3].SupersededBy, reached[1].SupersededBy = nil, []string{"fact/newer"} // fact/vehicle: the reranker's favourite
	keys, out = rank(t, s, KVRankIn{Reached: reached, Context: "apple", Rerank: true})
	if keys[3] != "fact/vehicle" || out.RankedBy != RankedByRerank {
		t.Fatalf("after a rerank: %q by %s", keys, out.RankedBy)
	}
}

func scored(key string, v float64) store.Reached { return store.Reached{Key: key, Score: &v, Depth: 2} }

func keysOf(list []store.Reached) []string {
	var keys []string
	for _, r := range list {
		keys = append(keys, r.Key)
	}
	return keys
}

// Freshness: equal scores go newer first; a key under a lasting prefix of the roles (here rule/ and fact/) ages six times
// slower than the rest, so an old rule/ with a clearly higher score still beats a fresh weak now/, where a known/ of the
// same age and score does not; a negative score is demoted by age too.
func TestKVRankFreshnessDemotesByAge(t *testing.T) {
	now := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	roles := system.Resolve(system.ResolveIn{Notes: []system.Note{{Key: "system/lasting", Value: "rule/ fact/"}}}).Roles
	list := []store.Reached{scored("fact/old", 0.5), scored("fact/new", 0.5)}
	freshen(list, map[string]time.Time{"fact/old": now.Add(-60 * day), "fact/new": now.Add(-day)}, now, roles)
	if !slices.Equal(keysOf(list), []string{"fact/new", "fact/old"}) {
		t.Fatalf("equal scores: %q", keysOf(list))
	}
	times := map[string]time.Time{"rule/x": now.Add(-90 * day), "known/x": now.Add(-90 * day), "now/y": now}
	list = []store.Reached{scored("now/y", 0.3), scored("rule/x", 0.8)}
	freshen(list, times, now, roles)
	if !slices.Equal(keysOf(list), []string{"rule/x", "now/y"}) || math.Abs(*list[0].Score-0.8/1.5) > 1e-9 || *list[1].Score != 0.3 {
		t.Fatalf("old rule/ 0.8 vs fresh now/ 0.3: %q %v %v", keysOf(list), *list[0].Score, *list[1].Score)
	}
	list = []store.Reached{scored("now/y", 0.3), scored("known/x", 0.8)}
	freshen(list, times, now, roles)
	if !slices.Equal(keysOf(list), []string{"now/y", "known/x"}) || math.Abs(*list[1].Score-0.8/4) > 1e-9 {
		t.Fatalf("old known/ 0.8 (ages at 30 days) vs fresh now/ 0.3: %q %v", keysOf(list), *list[1].Score)
	}
	list = []store.Reached{scored("fact/old", -0.2), scored("fact/new", -0.2)}
	freshen(list, map[string]time.Time{"fact/old": now.Add(-60 * day), "fact/new": now}, now, roles)
	if !slices.Equal(keysOf(list), []string{"fact/new", "fact/old"}) || math.Abs(*list[1].Score+0.2*(1+60.0/180)) > 1e-9 {
		t.Fatalf("negative scores: %q %v", keysOf(list), *list[1].Score)
	}
	list = []store.Reached{scored("fact/a", 0.1), scored("fact/b", 0.9)}
	freshen(list, nil, now, roles)
	if !slices.Equal(keysOf(list), []string{"fact/a", "fact/b"}) {
		t.Fatalf("no times, no change: %q", keysOf(list))
	}
}

// A rank with a clock names the freshness in rank_why and, the notes being of one age, keeps their order, each fact/ score
// (fact/ a lasting prefix of the store's roles) x 1/(1 + 10/180) at 10 days; without one (as every read without Now)
// nothing changes and rank_why does not name it; the reranked head is demoted too; with nothing reached there is nothing
// to age and nothing said.
func TestKVRankFreshnessIsNamedAndNeedsTheClock(t *testing.T) {
	s, _, reached := rankFixture(t)
	if _, err := s.Store.KVWrite(context.Background(), store.GlobalProject, map[string]string{"system/lasting": "fact/"}, nil); err != nil {
		t.Fatal(err)
	}
	kvFreshWhy := kvFreshWhy(system.Resolve(system.ResolveIn{Notes: []system.Note{{Key: "system/lasting", Value: "fact/"}}}).Roles)
	kv, err := s.Store.KVRead(context.Background(), "p", []string{"fact/fruit"}, nil, time.Time{})
	if err != nil || len(kv) != 1 {
		t.Fatal(kv, err)
	}
	later, f := kv[0].Time.Add(10*24*time.Hour), 1/(1+10.0/180)
	want := []string{"fact/fruit", "fact/fruit2", "fact/other", "fact/vehicle"}
	keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple", Now: later})
	if !slices.Equal(keys, want) || !slices.Contains(out.Why, kvFreshWhy) || math.Abs(*out.Reached[0].Score-f) > 1e-6 {
		t.Fatalf("with a clock: %q %q %v, want %v", keys, out.Why, *out.Reached[0].Score, f)
	}
	keys, out = rank(t, s, KVRankIn{Reached: reached, Context: "apple"})
	if !slices.Equal(keys, want) || slices.ContainsFunc(out.Why, func(w string) bool { return strings.HasPrefix(w, "fresh:") }) || math.Abs(*out.Reached[0].Score-1) > 1e-6 {
		t.Fatalf("without a clock: %q %q", keys, out.Why)
	}
	keys, out = rank(t, s, KVRankIn{Reached: reached, Context: "apple", Rerank: true, Now: later})
	if keys[0] != "fact/vehicle" || out.RankedBy != RankedByRerank || math.Abs(*out.Reached[0].Score-float64(float32(0.9))*f) > 1e-6 {
		t.Fatalf("the reranked head ages too: %q by %s, %v", keys, out.RankedBy, *out.Reached[0].Score)
	}
	if _, out := rank(t, s, KVRankIn{Context: "apple", Now: later}); slices.ContainsFunc(out.Why, func(w string) bool { return strings.HasPrefix(w, "fresh:") }) {
		t.Fatalf("nothing reached: %q", out.Why)
	}
	// a superseded key stays below every current one after the freshness too, however fresh it is
	reached[3].SupersededBy = []string{"fact/newer"} // fact/fruit: the best for "apple"
	if keys, out := rank(t, s, KVRankIn{Reached: reached, Context: "apple", Now: later}); keys[3] != "fact/fruit" || !slices.Contains(out.Why, kvFreshWhy) {
		t.Fatalf("superseded with a clock: %q %q", keys, out.Why)
	}
}
