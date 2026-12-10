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

// firedTimer is a rel.Timer whose channel the test fires (a send); it never fires by itself. The handler's own 1 s deadline
// (an OS wait, wall time) stays real: every fake here answers at once or when its ctx ends, so none reaches it.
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

// unmeasured is the line rel.Lines opens a classifier's judgement with (pinned here as the answer's contract).
const unmeasured = "relations: labels are the classifier's yes/no answers to the hook/rel/ask/ notes, not measured: read both notes before you link"

const writeB = `{"project":"p","set":{"rule/b":"deploy by ci"}}`

// (i) a watched key written next to an existing one: the answer names the classifier's label for the pair.
func TestKVWriteRelationsNameTheLabel(t *testing.T) {
	fake := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return rel.Yes, nil }}
	never := firedTimer(nil)
	srv, _ := relServer(t, relNotes("on"), fake, never.timer)
	resp, raw := writeRel(t, srv, writeB)
	want := []string{unmeasured, "rule/b supersedes rule/a (1.00): kv_link rule/b supersedes rule/a"}
	if fake.calls() != 1 || !slices.Equal(resp.Relations, want) {
		t.Fatalf("calls=%d relations %q, want %q (%s)", fake.calls(), resp.Relations, want, raw)
	}
}

// more watched keys than a write judges: the first three by key are judged, the rest named in one line.
func TestKVWriteRelationsNameTheKeysPastTheCap(t *testing.T) {
	fake := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return rel.No, nil }}
	never := firedTimer(nil)
	srv, _ := relServer(t, relNotes("on"), fake, never.timer)
	code, raw := post(t, srv, "/kv/write", `{"project":"p","set":{"rule/b":"x","rule/c":"x","rule/d":"x","rule/e":"x","rule/f":"x"}}`)
	var resp KVWriteResponse
	if err := json.Unmarshal([]byte(raw), &resp); code != 200 || err != nil || resp.Written != 5 {
		t.Fatalf("the write is committed as before: %d %v %s", code, err, raw)
	}
	if last := resp.Relations[len(resp.Relations)-1]; last != "relations: not judged (at most 3 keys a write): rule/e rule/f" {
		t.Fatalf("last line %q (%s)", last, raw)
	}
	for _, l := range resp.Relations {
		if strings.HasPrefix(l, "rule/e") || strings.HasPrefix(l, "rule/f") {
			t.Fatalf("a key past the cap was judged: %q", l)
		}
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

// (iv) an answer that is not yes or no, (v) a classifier that blocks until its ctx ends while the bound fires: the pair
// is near with the reason, and the handler returns.
func TestKVWriteRelationsNearWhenNoLabel(t *testing.T) {
	garbage := &countFake{answer: func(context.Context, rel.ClassifyIn) (string, error) { return "banana", nil }}
	never := firedTimer(nil)
	srv, _ := relServer(t, relNotes("on"), garbage, never.timer)
	resp, raw := writeRel(t, srv, writeB)
	want := []string{"rule/b near rule/a (1.00)", `relations: near only, no classifier label: not yes or no: "banana"`}
	if !slices.Equal(resp.Relations, want) {
		t.Fatalf("garbage: relations %q, want %q (%s)", resp.Relations, want, raw)
	}
	fired := make(firedTimer, 8)
	block := &countFake{answer: func(ctx context.Context, _ rel.ClassifyIn) (string, error) {
		select { // the bound fires while the classifier waits
		case fired <- time.Time{}:
		default:
		}
		<-ctx.Done() // it answers only when Judge gives up on it
		return "", ctx.Err()
	}}
	srv, _ = relServer(t, relNotes("on"), block, fired.timer)
	resp, raw = writeRel(t, srv, writeB)
	want = []string{"rule/b near rule/a (1.00)", "relations: near only, no classifier label: no answer in 1s"}
	if block.calls() == 0 || !slices.Equal(resp.Relations, want) {
		t.Fatalf("blocked: calls=%d relations %q, want %q (%s)", block.calls(), resp.Relations, want, raw)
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
