// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// nearFixture writes notes of project p and global ones, each with its vector as the ingest gives it ("key: value"
// through fakeVec), and returns a Service whose embedder is the fake.
func nearFixture(t *testing.T) (*Service, *fakeModels) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	notes := map[string]string{"rule/apple1": "apple pie", "rule/apple2": "green apple", "now/apple": "apple now",
		"fact/vehicle": "a car engine", "fact/car": "an old car note", "global/rule/gapple": "apple tree", "global/rule/new": "apple old"}
	if _, err := st.KVWrite(ctx, "p", notes, nil); err != nil {
		t.Fatal(err)
	}
	vec, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.KVPending(ctx, 20)
	if err != nil || len(pending) != len(notes) {
		t.Fatalf("%d pending: %v", len(pending), err)
	}
	for _, p := range pending {
		if err := vec.Add(ctx, p.ID, fakeVec(p.Text)); err != nil {
			t.Fatal(err)
		}
	}
	fake := &fakeModels{}
	return &Service{Store: st, KVVec: vec, Models: fake}, fake
}

func nearKeys(hits []KVNearHit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Key)
	}
	return out
}

// by meaning: one embed call for every written note; each note's nearest under the prefixes, best first (a tie by key),
// cut at Limit; the written note itself and keys outside the prefixes never come back; the same key in the other scope
// (global/rule/new beside a project rule/new) is another note and does.
func TestKVNearByMeaningOneEmbedForAllNotes(t *testing.T) {
	s, fake := nearFixture(t)
	out, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Limit: 2, Prefixes: []string{"rule/", "fact/"},
		Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}, {Key: "fact/car", Value: "a red car"}}})
	if err != nil || out.By != RankedByEmbed || fake.embeds != 1 {
		t.Fatalf("%v %+v embeds=%d", err, out, fake.embeds)
	}
	if got := nearKeys(out.Near["rule/new"]); !slices.Equal(got, []string{"global/rule/gapple", "global/rule/new"}) {
		t.Fatalf("rule/new: %v", got)
	}
	if got := nearKeys(out.Near["fact/car"]); len(got) == 0 || got[0] != "fact/vehicle" || slices.Contains(got, "fact/car") {
		t.Fatalf("fact/car: %v", got)
	}
	for _, h := range out.Near["rule/new"] {
		if h.Score < 0.99 || h.Value == "" {
			t.Fatalf("a nearest note by meaning carries its value and cosine: %+v", h)
		}
	}
	out, err = s.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "global/rule/new", Value: "apple cake"}}})
	if got := nearKeys(out.Near["global/rule/new"]); err != nil || !slices.Equal(got, []string{"global/rule/gapple", "rule/apple1", "rule/apple2"}) {
		t.Fatalf("limit 0 is 3, the global form of the key is dropped too: %v %v", got, err)
	}
}

// the embedder down, or no index: by words, each hit scored 0..1 as the share of the value's words it holds, the same
// filters; By fts and Why names the cause.
func TestKVNearFallsBackToWords(t *testing.T) {
	s, fake := nearFixture(t)
	fake.embedErr = errors.New("embedder down")
	in := KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}}}
	out, err := s.KVNear(context.Background(), in)
	if err != nil || out.By != RankedByFTS || len(out.Why) == 0 || !strings.Contains(out.Why[0], "embedder down") {
		t.Fatalf("%v %+v", err, out)
	}
	got := nearKeys(out.Near["rule/new"])
	if len(got) != 3 || slices.Contains(got, "now/apple") || slices.Contains(got, "rule/new") || !slices.Contains(got, "global/rule/new") {
		t.Fatalf("by words: %v", got)
	}
	for _, h := range out.Near["rule/new"] {
		if h.Score <= 0 || h.Score > 1 {
			t.Fatalf("a word score is 0..1: %+v", h)
		}
		if h.Key == "rule/apple1" && h.Score != 0.25 { // "apple cake": 1 of 2 terms held, over at least 4
			t.Fatalf("rule/apple1 scores %v, want 0.25", h.Score)
		}
	}
	s.KVVec = nil
	out, err = s.KVNear(context.Background(), in)
	if err != nil || out.By != RankedByFTS || len(out.Why) == 0 || !strings.Contains(out.Why[0], "no embedder or vector index") {
		t.Fatalf("no index: %v %+v", err, out)
	}
}

// notes not embedded yet (the server gives them vectors at its next interval: a fresh store, a burst of writes): the
// meaning search answers nothing for a note, so that note is looked up by words; By fts, Why names it.
func TestKVNearNoVectorYetFallsBackToWords(t *testing.T) {
	s, fake := nearFixture(t)
	empty, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.KVVec = empty
	out, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}}})
	if err != nil || out.By != RankedByFTS || fake.embeds != 1 || len(out.Why) == 0 || !strings.Contains(out.Why[0], "rule/new") {
		t.Fatalf("%v %+v embeds=%d", err, out, fake.embeds)
	}
	if got := nearKeys(out.Near["rule/new"]); len(got) != 3 || slices.Contains(got, "rule/new") {
		t.Fatalf("by words: %v", got)
	}
}

// the same bare key in the other scope is another note (a project rule/x beside global/rule/x may contradict it): only
// the written note itself, in its own scope, is dropped.
func TestKVNearKeepsTheOtherScopesNoteOfTheSameKey(t *testing.T) {
	s, fake := nearFixture(t)
	fake.embedErr = errors.New("embedder down") // by words: the fixture's global/rule/new holds "apple"
	out, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple old"}}})
	if got := nearKeys(out.Near["rule/new"]); err != nil || !slices.Contains(got, "global/rule/new") {
		t.Fatalf("project rule/new: the global note of the same key is near: %v %v", got, err)
	}
	out, err = s.KVNear(context.Background(), KVNearIn{Project: "global", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple old"}}})
	if got := nearKeys(out.Near["rule/new"]); err != nil || slices.Contains(got, "global/rule/new") {
		t.Fatalf("written in the global project: rule/new is global/rule/new itself: %v %v", got, err)
	}
}

// words: each prefix is its own search, so notes of other shelves matching better never crowd the shelf's notes out.
func TestKVNearByWordsSearchesEachShelf(t *testing.T) {
	s, fake := nearFixture(t)
	fake.embedErr = errors.New("embedder down")
	crowd := map[string]string{}
	for i := range 40 {
		crowd[fmt.Sprintf("now/crowd%02d", i)] = "zebra quartz zebra quartz"
	}
	crowd["rule/zq"] = "a zebra rule"
	if _, err := s.Store.KVWrite(context.Background(), "p", crowd, nil); err != nil {
		t.Fatal(err)
	}
	out, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "zebra quartz"}}})
	if got := nearKeys(out.Near["rule/new"]); err != nil || !slices.Contains(got, "rule/zq") {
		t.Fatalf("rule/zq is found past 40 better now/ matches: %v %v", got, err)
	}
}

// deadlineModels records the deadline of the ctx each embed call gets, and answers nothing useful.
type deadlineModels struct{ got []time.Time }

func (d *deadlineModels) Embed(ctx context.Context, _ []string) ([][]float32, error) {
	dl, _ := ctx.Deadline()
	d.got = append(d.got, dl)
	return nil, errors.New("embedder slow")
}

func (d *deadlineModels) Rerank(context.Context, string, []string) ([]float32, error) {
	return nil, errors.New("no reranker")
}

// the step's one bound: the embed call gets a deadline before the caller's, so the word fallback still has time; no
// test waits for it (the deadline is read, never reached).
func TestKVNearEmbedEndsBeforeTheBound(t *testing.T) {
	s, _ := nearFixture(t)
	m := &deadlineModels{}
	s.Models = m
	start := time.Now() // read, never waited on: the share is checked against it with a minute's slack
	bound := start.Add(4 * time.Hour)
	ctx, cancel := context.WithDeadline(context.Background(), bound)
	defer cancel()
	out, err := s.KVNear(ctx, KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}}})
	if err != nil || out.By != RankedByFTS || len(out.Near["rule/new"]) == 0 {
		t.Fatalf("by words after the embed failed: %v %+v", err, out)
	}
	want := start.Add(3 * time.Hour) // 3/4 of the 4 hours left
	if len(m.got) != 1 || m.got[0].Before(want.Add(-time.Minute)) || m.got[0].After(want.Add(time.Minute)) {
		t.Fatalf("embed deadlines %v, want one at 3/4 of the time left, about %v", m.got, want)
	}
}

// boundModels is a meaning search that runs to the end of the caller's bound, as the live one did (thousands of notes:
// the embed and the live reads past its share): its embed answers only when bound is over.
type boundModels struct{ bound context.Context }

func (b boundModels) Embed(context.Context, []string) ([][]float32, error) {
	<-b.bound.Done()
	return nil, b.bound.Err()
}

func (b boundModels) Rerank(context.Context, string, []string) ([]float32, error) {
	return nil, errors.New("no reranker")
}

// a store of live size and a meaning search that runs to the end of the bound: the word search, started beside it,
// still answers (it reads the store under the same ctx, so an answer means it ended before the bound), and Why says
// how without "deadline exceeded". The bound (1 s, rel.Budget) is reached once: a search that runs to it is the case.
func TestKVNearWordsAnswerWhenMeaningRunsToTheBound(t *testing.T) {
	s, _ := nearFixture(t)
	big := map[string]string{"known/zq": "a zebra quartz note"}
	shelves := []string{"rule/", "known/", "fact/", "now/"}
	for i := range 3000 {
		big[fmt.Sprintf("%sbig%04d", shelves[i%len(shelves)], i)] = fmt.Sprintf("note %d about thing%d and other%d", i, i%50, i%70)
	}
	if _, err := s.Store.KVWrite(context.Background(), "p", big, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s.Models = boundModels{bound: ctx}
	out, err := s.KVNear(ctx, KVNearIn{Project: "p", Prefixes: []string{"rule/", "known/", "lesson/", "fact/"},
		Notes: []KVNearNote{{Key: "known/new", Value: "zebra quartz"}}})
	if err != nil || out.By != RankedByFTS || !slices.Contains(nearKeys(out.Near["known/new"]), "known/zq") {
		t.Fatalf("by words beside a meaning search that runs to the bound: %v %+v", err, out)
	}
	if why := strings.Join(out.Why, "; "); strings.Contains(why, "deadline exceeded") || !strings.Contains(why, "share of the bound") {
		t.Fatalf("why: %q", why)
	}
}
