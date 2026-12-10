// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/rel"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// countFake is a rel.Fake that counts its calls; the classifier goroutines share it through its mutex.
type countFake struct {
	mu     sync.Mutex
	n      int
	answer func(ctx context.Context, in rel.ClassifyIn) (string, error)
}

func (c *countFake) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func (c *countFake) classifier() rel.Classifier {
	return rel.Fake{Answer: func(ctx context.Context, in rel.ClassifyIn) (string, error) {
		c.mu.Lock()
		c.n++
		c.mu.Unlock()
		return c.answer(ctx, in)
	}}
}

// firedTimer is a rel.Timer whose channel the test fires (a send); it never fires by itself, so no test waits on a clock.
type firedTimer chan time.Time

func (f firedTimer) timer(time.Duration) (<-chan time.Time, func() bool) {
	return f, func() bool { return true }
}

// relServer writes notes into project p, gives every note its vector (countModels: one direction for all, so every
// note is nearest at cosine 1) and serves with the classifier factory and the timer the test passes.
func relServer(t *testing.T, notes map[string]string, fake *countFake, timer rel.Timer) (*httptest.Server, *search.Service) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.KVWrite(ctx, "p", notes, nil); err != nil {
		t.Fatal(err)
	}
	vec, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.KVPending(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pending {
		if err := vec.Add(ctx, p.ID, []float32{1, 0}); err != nil {
			t.Fatal(err)
		}
	}
	svc := &search.Service{Store: st, KVVec: vec, Models: &countModels{}}
	srv := httptest.NewServer(Serve(ServeIn{Svc: svc, RelTimer: timer, Classifier: func(url, model string) rel.Classifier {
		if url != "http://fake/v1" || model != "m" {
			t.Errorf("the classifier is named by the notes: %q %q", url, model)
		}
		return fake.classifier()
	}}))
	t.Cleanup(srv.Close)
	return srv, svc
}

func relNotes(on string) map[string]string {
	n := map[string]string{"rule/a": "deploy by hand", "hook/classifier/url": "http://fake/v1", "hook/classifier/model": "m",
		rel.KeyAsk + rel.Supersedes: "Does NEW replace OLD?"}
	if on != "" {
		n["hook/rel"] = on
	}
	return n
}

func writeRel(t *testing.T, srv *httptest.Server, body string) (KVWriteResponse, string) {
	t.Helper()
	code, raw := post(t, srv, "/kv/write", body)
	var resp KVWriteResponse
	if err := json.Unmarshal([]byte(raw), &resp); code != 200 || err != nil || resp.Written != 1 {
		t.Fatalf("the write is committed as before: %d %v %s", code, err, raw)
	}
	return resp, raw
}

// wantLines is what the answer must say for rule/b: its nearest as KVNear reads them, judged by the same fake.
func wantLines(t *testing.T, svc *search.Service, fake *countFake, timer rel.Timer) []string {
	t.Helper()
	ctx := context.Background()
	near, err := svc.KVNear(ctx, search.KVNearIn{Project: "p", Notes: []search.KVNearNote{{Key: "rule/b", Value: "deploy by ci"}},
		Limit: rel.NearMax, Prefixes: rel.Shelves})
	if err != nil || len(near.Near["rule/b"]) == 0 {
		t.Fatalf("rule/a is nearest rule/b: %v %+v", err, near)
	}
	var notes []rel.Note
	for _, h := range near.Near["rule/b"] {
		notes = append(notes, rel.Note{Key: h.Key, Value: h.Value, Score: h.Score})
	}
	asks := rel.ReadConfig(relNotes("on")).Asks // the questions the handler reads from the same notes
	return rel.Lines("rule/b", rel.Judge(ctx, rel.JudgeIn{New: rel.Note{Key: "rule/b", Value: "deploy by ci"}, Near: notes,
		Asks: asks, Classifier: fake.classifier(), Timer: timer}))
}

const writeB = `{"project":"p","set":{"rule/b":"deploy by ci"}}`

// (i) a watched key written next to an existing one: the answer names the classifier's label for the pair.
func TestKVWriteRelationsNameTheLabel(t *testing.T) {
	fake := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return rel.Yes, nil }}
	never := firedTimer(nil)
	srv, svc := relServer(t, relNotes("on"), fake, never.timer)
	resp, raw := writeRel(t, srv, writeB)
	if fake.calls() == 0 || len(resp.Relations) == 0 || !strings.Contains(resp.Relations[0], "rule/b "+rel.Supersedes+" rule/a") {
		t.Fatalf("calls=%d %s", fake.calls(), raw)
	}
	if want := wantLines(t, svc, fake, never.timer); !slices.Equal(resp.Relations, want) {
		t.Fatalf("relations %q, want %q", resp.Relations, want)
	}
}

// (ii) hook/rel absent, (iii) a key outside the shelves, (vi) hook/rel unreadable: the classifier is never asked; only
// the unreadable note says so, in one line.
func TestKVWriteRelationsOffAskNothing(t *testing.T) {
	never := firedTimer(nil)
	for _, c := range []struct{ name, on, body, line string }{
		{"absent", "", writeB, ""},
		{"now key", "on", `{"project":"p","set":{"now/x":"busy"}}`, ""},
		{"maybe", "maybe", writeB, rel.KeyOn},
	} {
		fake := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return rel.Yes, nil }}
		srv, _ := relServer(t, relNotes(c.on), fake, never.timer)
		resp, raw := writeRel(t, srv, c.body)
		if fake.calls() != 0 {
			t.Fatalf("%s: the classifier was asked %d times", c.name, fake.calls())
		}
		if c.line == "" && strings.Contains(raw, `"relations"`) {
			t.Fatalf("%s: no relations field expected: %s", c.name, raw)
		}
		if c.line != "" && (len(resp.Relations) != 1 || !strings.Contains(resp.Relations[0], c.line)) {
			t.Fatalf("%s: one line naming %s: %s", c.name, c.line, raw)
		}
	}
}

// (iv) an answer that is not a label, (v) a classifier that blocks until its ctx ends while the bound fires: the pair
// is near, and the handler returns.
func TestKVWriteRelationsNearWhenNoLabel(t *testing.T) {
	garbage := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return "banana", nil }}
	never := firedTimer(nil)
	srv, svc := relServer(t, relNotes("on"), garbage, never.timer)
	resp, raw := writeRel(t, srv, writeB)
	if len(resp.Relations) == 0 || !strings.Contains(resp.Relations[0], " "+rel.Near+" ") {
		t.Fatalf("garbage: %s", raw)
	}
	if want := wantLines(t, svc, garbage, never.timer); !slices.Equal(resp.Relations, want) {
		t.Fatalf("garbage: relations %q, want %q", resp.Relations, want)
	}
	fired := make(firedTimer, 8)
	block := &countFake{answer: func(ctx context.Context, _ rel.ClassifyIn) (string, error) {
		select { // the bound fires while the classifier waits
		case fired <- time.Time{}:
		default:
		}
		<-ctx.Done()
		return "", ctx.Err()
	}}
	srv, svc = relServer(t, relNotes("on"), block, fired.timer)
	resp, raw = writeRel(t, srv, writeB)
	if block.calls() == 0 || len(resp.Relations) == 0 || !strings.Contains(resp.Relations[0], " "+rel.Near+" ") {
		t.Fatalf("blocked: calls=%d %s", block.calls(), raw)
	}
	if want := wantLines(t, svc, block, fired.timer); !slices.Equal(resp.Relations, want) {
		t.Fatalf("blocked: relations %q, want %q", resp.Relations, want)
	}
}

// A question note of no relation keeps the feature off, said in one line; no question note at all: the nearest notes are
// told as near (the default) and the classifier is never asked.
func TestKVWriteRelationsQuestionNotes(t *testing.T) {
	never := firedTimer(nil)
	bad := relNotes("on")
	bad[rel.KeyAsk+"newer"] = "Is NEW newer?"
	fake := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return rel.Yes, nil }}
	srv, _ := relServer(t, bad, fake, never.timer)
	resp, raw := writeRel(t, srv, writeB)
	if fake.calls() != 0 || len(resp.Relations) != 1 || !strings.Contains(resp.Relations[0], rel.KeyAsk+"newer") {
		t.Fatalf("bad ask: calls=%d %s", fake.calls(), raw)
	}

	none := relNotes("on")
	delete(none, rel.KeyAsk+rel.Supersedes)
	fake = &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return rel.Yes, nil }}
	srv, _ = relServer(t, none, fake, never.timer)
	resp, raw = writeRel(t, srv, writeB)
	if fake.calls() != 0 || len(resp.Relations) != 2 || !strings.Contains(resp.Relations[0], "rule/b "+rel.Near+" rule/a") ||
		!strings.Contains(resp.Relations[1], rel.KeyAsk) {
		t.Fatalf("no ask: calls=%d %s", fake.calls(), raw)
	}
}
