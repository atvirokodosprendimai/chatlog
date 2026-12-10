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
	"sync"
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

// fakeBound is a caller's bound the test ends: no deadline (no wall clock is read), Done when end is called, then
// DeadlineExceeded, as a bound that ran out.
type fakeBound struct {
	context.Context
	done chan struct{}
}

func newFakeBound() *fakeBound {
	return &fakeBound{Context: context.Background(), done: make(chan struct{})}
}

func (b *fakeBound) Done() <-chan struct{} { return b.done }

func (b *fakeBound) Err() error {
	select {
	case <-b.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (b *fakeBound) end() { close(b.done) }

// blockModels is an embedder that never answers: it says it was called (blocked closes), then waits for its ctx.
type blockModels struct{ blocked chan struct{} }

func (b blockModels) Embed(ctx context.Context, _ []string) ([][]float32, error) {
	close(b.blocked)
	<-ctx.Done()
	return nil, ctx.Err()
}

func (b blockModels) Rerank(context.Context, string, []string) ([]float32, error) {
	return nil, errors.New("no reranker")
}

// countReads is the store's reads, counted: entered and finds (KVFind calls begun and returned) and lives (KVLatestWith
// calls); found, when set, is closed when finds reaches findsAt. panicFind makes KVFind panic; blockFind makes it wait
// for its ctx to end and return its error, as a slow read the caller stops.
type countReads struct {
	st                    *store.Store
	findsAt               int
	found                 chan struct{}
	panicFind, blockFind  bool
	mu                    sync.Mutex
	entered, finds, lives int
}

func (c *countReads) KVFind(ctx context.Context, in store.KVFindIn) ([]store.KVFound, error) {
	c.mu.Lock()
	c.entered++
	c.mu.Unlock()
	if c.panicFind {
		panic("a KVFind that panics")
	}
	var out []store.KVFound
	var err error
	if c.blockFind {
		<-ctx.Done()
		err = ctx.Err()
	} else {
		out, err = c.st.KVFind(ctx, in)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finds++
	if c.found != nil && c.finds == c.findsAt {
		close(c.found)
	}
	return out, err
}

// findCalls is how many KVFind calls began and how many returned.
func (c *countReads) findCalls() (entered, returned int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entered, c.finds
}

func (c *countReads) KVLatestWith(ctx context.Context, project string, rids []int64, prefix string, withDeleted bool) (map[int64]store.KV, error) {
	c.mu.Lock()
	c.lives++
	c.mu.Unlock()
	return c.st.KVLatestWith(ctx, project, rids, prefix, withDeleted)
}

func (c *countReads) livesRead() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lives
}

// a store of live size and a meaning search that does not answer before the bound ends: the word search, started
// beside it, answers while it waits, and Why says how without "deadline exceeded". No wall clock on the way that
// passes: the test ends the bound once the embedder waits and the fakes say the 4 shelves were searched. Code that never
// starts the words beside the meaning search never searches them while it waits: the test fails after 5 s.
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
	reads := &countReads{st: s.Store, findsAt: 4, found: make(chan struct{})}
	m := blockModels{blocked: make(chan struct{})}
	s.Models, s.NearReads = m, reads
	s.NearShare = func(ctx context.Context) (context.Context, context.CancelFunc) { return context.WithCancel(ctx) } // its share: the whole bound
	bound := newFakeBound()
	type answer struct {
		out KVNearOut
		err error
	}
	got := make(chan answer, 1)
	go func() {
		out, err := s.KVNear(bound, KVNearIn{Project: "p", Prefixes: []string{"rule/", "known/", "lesson/", "fact/"},
			Notes: []KVNearNote{{Key: "known/new", Value: "zebra quartz"}}})
		got <- answer{out, err}
	}()
	<-m.blocked
	select {
	case <-reads.found:
	case <-time.After(5 * time.Second): // only on a failure: the passing way never reaches it
		bound.end()
		<-got
		t.Fatal("4 shelves not searched while the meaning search waited")
	}
	bound.end()
	a := <-got
	if a.err != nil || a.out.By != RankedByFTS || !slices.Contains(nearKeys(a.out.Near["known/new"]), "known/zq") {
		t.Fatalf("by words beside a meaning search that runs to the bound: %v %+v", a.err, a.out)
	}
	if why := strings.Join(a.out.Why, "; "); strings.Contains(why, "deadline exceeded") || !strings.Contains(why, "share of the bound") {
		t.Fatalf("why: %q", why)
	}
}

// by meaning, the live notes behind the vectors are read once for all written notes, never once a note (each read
// is every vector's id: ~170 ms at 5000 notes, kvnear_words.md).
func TestKVNearReadsTheLiveNotesOnceForAllNotes(t *testing.T) {
	s, _ := nearFixture(t)
	reads := &countReads{st: s.Store}
	s.NearReads = reads
	out, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Limit: 2, Prefixes: []string{"rule/", "fact/"},
		Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}, {Key: "fact/car", Value: "a red car"}, {Key: "rule/x", Value: "apple x"}}})
	if err != nil || out.By != RankedByEmbed || len(out.Near["rule/x"]) == 0 || len(out.Near["fact/car"]) == 0 {
		t.Fatalf("%v %+v", err, out)
	}
	if n := reads.livesRead(); n != 1 {
		t.Fatalf("the live notes read %d times for 3 notes, want 1", n)
	}
}

// the meaning search answers every note: the word search is stopped and waited for, so the call returns only after
// its read returned (a read that waits for its ctx: it returns only when stopped); nothing outlives the call.
func TestKVNearStopsAndAwaitsTheWordsWhenMeaningAnswersAll(t *testing.T) {
	s, _ := nearFixture(t)
	reads := &countReads{st: s.Store, blockFind: true}
	s.NearReads = reads
	out, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"rule/", "fact/"},
		Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}, {Key: "fact/car", Value: "a red car"}}})
	if err != nil || out.By != RankedByEmbed {
		t.Fatalf("%v %+v", err, out)
	}
	if entered, returned := reads.findCalls(); entered == 0 || returned != entered {
		t.Fatalf("KVFind calls: %d begun, %d returned when KVNear returned", entered, returned)
	}
}

// a word search that panics (no request goroutine to unwind to) is the call's error, not a dead server, and is
// waited for.
func TestKVNearWordsPanicIsAnError(t *testing.T) {
	s, fake := nearFixture(t)
	fake.embedErr = errors.New("embedder down") // the words are needed
	s.NearReads = &countReads{st: s.Store, panicFind: true}
	_, err := s.KVNear(context.Background(), KVNearIn{Project: "p", Prefixes: []string{"rule/"}, Notes: []KVNearNote{{Key: "rule/new", Value: "apple cake"}}})
	if err == nil || !strings.Contains(err.Error(), "panic: a KVFind that panics") {
		t.Fatalf("want the panic as the error, got %v", err)
	}
}
