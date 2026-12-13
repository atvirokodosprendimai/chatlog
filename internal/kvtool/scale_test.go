// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// countingNotes is the store behind the Notes port, counting the calls a run makes: their number is the bound a run
// keeps, whatever the size of the store (the slow autolink asked Projects, one scan of the exchanges per project).
type countingNotes struct {
	*store.Store
	calls map[string]int
}

func (c *countingNotes) KVRead(ctx context.Context, project string, keys, prefixes []string, at time.Time) ([]store.KV, error) {
	c.calls["KVRead"]++
	return c.Store.KVRead(ctx, project, keys, prefixes, at)
}

func (c *countingNotes) KVHeads(ctx context.Context, project, prefix string) ([]store.KVHead, error) {
	c.calls["KVHeads"]++
	return c.Store.KVHeads(ctx, project, prefix)
}

func (c *countingNotes) KVEdges(ctx context.Context, project string, keys []string, at time.Time) (map[string][]store.Edge, map[string][]store.Edge, error) {
	c.calls["KVEdges"]++
	return c.Store.KVEdges(ctx, project, keys, at)
}

func (c *countingNotes) KVLink(ctx context.Context, project string, add, del []store.Link) error {
	c.calls["KVLink"]++
	return c.Store.KVLink(ctx, project, add, del)
}

func (c *countingNotes) AllAliases(ctx context.Context) ([]string, error) {
	c.calls["AllAliases"]++
	return c.Store.AllAliases(ctx)
}

// stepClock is a fake clock that moves step at every reading: each progress check sees time pass.
func stepClock(step time.Duration) func() time.Time {
	t := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	return func() time.Time { t = t.Add(step); return t }
}

const scaleKeys = 3000

// scaleFixture writes scaleKeys generated notes over seven prefixes, each naming the next, a link out of every other one,
// and an 8-d vector for each.
func scaleFixture(t *testing.T) (*store.Store, fakeVectors) {
	t.Helper()
	ctx, s := context.Background(), openStore(t)
	prefixes := []string{"rule/", "known/", "lesson/", "fact/", "tool/", "lib/", "task/"}
	key := func(i int) string { return fmt.Sprintf("%sk%04d", prefixes[i%len(prefixes)], i) }
	notes := map[string]string{}
	for i := range scaleKeys {
		notes[key(i)] = fmt.Sprintf("note %d see %s", i, key((i+1)%scaleKeys))
	}
	if _, err := s.KVWrite(ctx, "p", notes, nil); err != nil {
		t.Fatal(err)
	}
	var links []store.Link
	for i := 0; i < scaleKeys; i += 2 {
		links = append(links, store.Link{S: key(i), P: "see_also", O: fmt.Sprintf("chat:%d", i)})
	}
	if err := s.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	heads, err := s.KVHeads(ctx, "p", "")
	if err != nil || len(heads) != scaleKeys {
		t.Fatalf("%d heads: %v", len(heads), err)
	}
	vecs := fakeVectors{}
	for i, h := range heads {
		v := make([]float32, 8)
		for j := range v {
			v[j] = float32((i*7+j*13)%17) - 8
		}
		vecs[h.Rid] = v
	}
	return s, vecs
}

// A run over a few thousand notes makes store calls that grow only by the chunk: autolink one read of the notes, one of
// the aliases and one edge read per 400 notes; --similar one read of the heads and one edge read per 400 notes. Its
// progress goes to its own writer.
func TestAutolinkAndSimilarCallsStayBounded(t *testing.T) {
	ctx := context.Background()
	s, vecs := scaleFixture(t)
	c := &countingNotes{Store: s, calls: map[string]int{}}
	var out, prog bytes.Buffer
	a, err := Autolink(ctx, AutolinkIn{Roles: setupRoles(t), Store: c, Project: "p", Dry: true, Out: &out, Progress: &prog, Now: stepClock(5 * time.Second)})
	if err != nil || a.Found.Keys != scaleKeys || len(a.Found.Links) != scaleKeys {
		t.Fatalf("%d keys %d links %v", a.Found.Keys, len(a.Found.Links), err)
	}
	if want := (map[string]int{"KVRead": 1, "AllAliases": 1, "KVEdges": (scaleKeys + edgesChunk - 1) / edgesChunk}); fmt.Sprint(c.calls) != fmt.Sprint(want) {
		t.Fatalf("autolink calls %v, want %v", c.calls, want)
	}
	if want := "autolink: read 3000 notes (5s)\nautolink: found 3000 edges (10s)\n"; prog.String() != want {
		t.Fatalf("progress %q, want %q", prog.String(), want)
	}
	if strings.Contains(out.String(), "autolink:") {
		t.Fatalf("progress in the report: %s", out.String())
	}

	c.calls = map[string]int{}
	prog.Reset()
	r, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: c, Vectors: vecs, Project: "p", MinScore: 0.5, Dry: true, Out: &bytes.Buffer{}, Progress: &prog,
		Now: stepClock(5 * time.Second), Workers: 4})
	if err != nil || r.Keys != scaleKeys || r.Under != scaleKeys || r.NoVector != 0 || r.Candidates == 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if want := (map[string]int{"KVHeads": 1, "KVEdges": (scaleKeys + edgesChunk - 1) / edgesChunk}); fmt.Sprint(c.calls) != fmt.Sprint(want) {
		t.Fatalf("similar calls %v, want %v", c.calls, want)
	}
	lines := strings.Split(strings.TrimSpace(prog.String()), "\n")
	if len(lines) != 3+(scaleKeys+similarChunk-1)/similarChunk || lines[0] != "autolink: read 3000 notes (5s)" || lines[3] != "autolink: looked at 0 of 3000 notes (20s)" {
		t.Fatalf("progress:\n%s", prog.String())
	}

	// the same run in one lane finds the same: the lanes change nothing of the result
	one, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: vecs, Project: "p", MinScore: 0.5, Dry: true, Out: &bytes.Buffer{}, Workers: 1})
	if err != nil || fmt.Sprint(one.Links) != fmt.Sprint(r.Links) || one.Both != r.Both {
		t.Fatalf("one lane differs: %d vs %d links, %v", len(one.Links), len(r.Links), err)
	}
}

// Without a clock or a writer a run says nothing; a clock that does not move says nothing either.
func TestProgressNeedsAWriterAClockAndTime(t *testing.T) {
	var w bytes.Buffer
	newProgress(nil, stepClock(time.Hour)).say("x")
	newProgress(&w, nil).say("x")
	p := newProgress(&w, stepClock(time.Second))
	p.say("a") // 1 s
	p.say("b") // 2 s
	p.say("c") // 3 s: printed
	p.say("d") // 4 s
	if w.String() != "autolink: c (3s)\n" {
		t.Fatalf("%q", w.String())
	}
}
