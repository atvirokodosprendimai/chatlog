// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// fakeVectors stands in for the kv-vectors index: a vector per rid, and none for a rid not in it.
type fakeVectors map[int64][]float32

func (f fakeVectors) Get(_ context.Context, ids []int64) (map[int64][]float32, error) {
	out := map[int64][]float32{}
	for _, id := range ids {
		if v, ok := f[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

// similarFixture writes the notes of project p and gives each named key its vector, by the rid of its last row.
// In 2-D: rule/a (1,0); rule/b 0.95 from a; rule/c 0.80 from a, 0.95 from b; fact/d 0.60 from c, 0.31 from b, 0 from a.
// now/x, waits/w and todo/t sit right beside rule/a and must never be picked; rule/full has 5 links and points away;
// known/e has no vector yet. rule/c already links rule/a (an edge the other way round must not be written again).
func similarFixture(t *testing.T) (*store.Store, fakeVectors) {
	t.Helper()
	ctx, s := context.Background(), openStore(t)
	notes := map[string]string{"rule/a": "RULE alpha", "rule/b": "RULE beta", "rule/c": "RULE gamma", "fact/d": "FACT delta",
		"now/x": "STATE", "waits/w": "WAIT", "todo/t": "TODO", "rule/full": "RULE linked enough", "known/e": "KNOWN no vector"}
	if _, err := s.KVWrite(ctx, "p", notes, nil); err != nil {
		t.Fatal(err)
	}
	links := []store.Link{{S: "rule/c", P: "see_also", O: "rule/a"}}
	for _, o := range []string{"chat:1", "chat:2", "chat:3", "chat:4", "chat:5"} {
		links = append(links, store.Link{S: "rule/full", P: "see_also", O: o})
	}
	if err := s.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	heads, err := s.KVHeads(ctx, "p", "")
	if err != nil {
		t.Fatal(err)
	}
	at := map[string][]float32{"rule/a": {1, 0}, "rule/b": {0.95, 0.31}, "rule/c": {0.8, 0.6}, "fact/d": {0, 1},
		"now/x": {1, 0.01}, "waits/w": {1, 0.02}, "todo/t": {1, -0.01}, "rule/full": {0, -1}}
	vecs := fakeVectors{}
	for _, h := range heads {
		if v, ok := at[h.Key]; ok {
			vecs[h.Rid] = v
		}
	}
	if len(vecs) != len(at) {
		t.Fatalf("heads: %+v", heads)
	}
	return s, vecs
}

func TestSimilarLinksEachUnderLinkedNoteToItsNearest(t *testing.T) {
	ctx := context.Background()
	s, vecs := similarFixture(t)
	var dry bytes.Buffer
	out, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: vecs, Project: "p", K: 2, MinScore: 0.5, Dry: true, Out: &dry})
	if err != nil {
		t.Fatal(err)
	}
	// subjects: fact/d known/e rule/a rule/b rule/c rule/full (now/ waits/ todo/ are not autolink's default similar prefixes)
	if out.Keys != 6 || out.Under != 5 || out.NoVector != 1 || out.Candidates != 5 || out.Both != 3 {
		t.Fatalf("counts %+v\n%s", out, dry.String())
	}
	want := []store.Link{{S: "fact/d", P: "see_also", O: "rule/c", By: "me"}, {S: "rule/a", P: "see_also", O: "rule/b", By: "me"}, {S: "rule/b", P: "see_also", O: "rule/c", By: "me"}}
	if !slices.Equal(out.Links, want) {
		t.Fatalf("links\n%v\nwant\n%v", out.Links, want)
	}
	head := "keys 6, with fewer than 5 links: 5, no_vector 1, candidate edges 5 (score >= 0.50: 3), pairs found from both ends 3\n" +
		"scores of the top 2 per key, before --min-score:\n0.95\t1\n0.90\t1\n0.60\t1\n0.30\t1\n0.00\t1\n"
	if !strings.HasPrefix(dry.String(), head) || !strings.Contains(dry.String(), "0.600\tfact/d\trule/c\n\tfact/d: FACT delta\n\trule/c: RULE gamma\n") {
		t.Fatalf("dry:\n%s", dry.String())
	}
	if o, in, _ := s.KVEdges(ctx, "p", []string{"rule/a", "rule/b"}, time.Time{}); len(o["rule/a"])+len(o["rule/b"])+len(in["rule/b"]) != 0 {
		t.Fatalf("a dry run wrote: %v %v", o, in)
	}

	var buf bytes.Buffer
	out, err = Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: vecs, Project: "p", K: 2, MinScore: 0.5, Out: &buf, Batch: 2})
	if err != nil || out.Failed != 0 || !strings.HasSuffix(buf.String(), "batch 1: ok\nbatch 2: ok\n") {
		t.Fatalf("%+v %v\n%s", out, err, buf.String())
	}
	o, _, err := s.KVEdges(ctx, "p", []string{"rule/a", "rule/b", "fact/d"}, time.Time{})
	edge := func(o string) []store.Edge { return []store.Edge{{P: "see_also", O: o, By: "me"}} }
	if err != nil || !slices.Equal(o["rule/a"], edge("rule/b")) || !slices.Equal(o["rule/b"], edge("rule/c")) || !slices.Equal(o["fact/d"], edge("rule/c")) {
		t.Fatalf("written: %v %v", o, err)
	}
	// run again: every pair is now linked, so nothing new is found
	if again, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: vecs, Project: "p", K: 2, MinScore: 0.5, Out: &bytes.Buffer{}}); err != nil || len(again.Links) != 0 {
		t.Fatalf("second run: %+v %v", again.Links, err)
	}
}

func TestSimilarDefaultsAndNamedPrefixes(t *testing.T) {
	ctx := context.Background()
	s, vecs := similarFixture(t)
	// MinLinks 0 is 5 and K 0 is 3; prefix rule/ only: rule/full has 5 links, so rule/a, rule/b, rule/c are the subjects
	out, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: vecs, Project: "p", Prefixes: []string{"rule/"}, MinScore: 0.5, Dry: true, Out: &bytes.Buffer{}})
	if err != nil || out.Keys != 4 || out.Under != 3 {
		t.Fatalf("%+v %v", out, err)
	}
	for _, l := range out.Links {
		if l.S == "rule/full" || strings.HasPrefix(l.O, "now/") || strings.HasPrefix(l.O, "waits/") || strings.HasPrefix(l.O, "todo/") {
			t.Fatalf("a link that must not be: %v", l)
		}
	}
	// MinLinks 6 takes rule/full in too (it has 5)
	var six bytes.Buffer
	if out, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: vecs, Project: "p", Prefixes: []string{"rule/"}, MinLinks: 6, MinScore: 0.5, Dry: true, Out: &six}); err != nil || out.Under != 4 ||
		!strings.HasPrefix(six.String(), "keys 4, with fewer than 6 links: 4, ") {
		t.Fatalf("min links 6: %+v %v\n%s", out, err, six.String())
	}
	// an index with no vector of any note is an error, not every note counted as no_vector
	if _, err := Similar(ctx, SimilarIn{Roles: setupRoles(t), Store: s, Vectors: fakeVectors{}, Project: "p", MinScore: 0.5, Dry: true, Out: &bytes.Buffer{}}); err == nil || !strings.Contains(err.Error(), "none of the 9 notes has a stored vector") {
		t.Fatalf("no vectors: %v", err)
	}
}
