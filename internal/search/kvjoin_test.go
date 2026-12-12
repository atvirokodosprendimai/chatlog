// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package search

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

func kh(key string, score float32, used bool) KVHit {
	return khp("p", key, score, used)
}

func khp(project, key string, score float32, used bool) KVHit {
	return KVHit{KV: store.KV{Key: key, Project: project, Value: key, Used: used}, Score: score}
}

// scoresText is key=score per hit, key@project when the project is not p.
func scoresText(hits []KVHit) string {
	var parts []string
	for _, h := range hits {
		k := h.Key
		if h.Project != "p" {
			k += "@" + h.Project
		}
		parts = append(parts, fmt.Sprintf("%s=%g", k, h.Score))
	}
	return strings.Join(parts, " ")
}

// The join of several phrasings' hits: each note once at its best score, a note found by one phrasing only kept, the
// limit cut after the join, own notes before used ones, ties by key; one list is the answer as it came.
func TestJoinKVHits(t *testing.T) {
	for _, c := range []struct {
		name  string
		lists [][]KVHit
		limit int
		want  string
	}{
		{"found only by the second phrasing", [][]KVHit{{kh("a", 0.9, false)}, {kh("c", 0.7, false)}}, 10, "a=0.9 c=0.7"},
		{"a note found twice once at its best score", [][]KVHit{{kh("a", 0.9, false), kh("b", 0.5, false)}, {kh("b", 0.8, false), kh("a", 0.6, false)}}, 10, "a=0.9 b=0.8"},
		{"best score of the later list wins", [][]KVHit{{kh("b", 0.5, false)}, {kh("a", 0.6, false), kh("b", 0.95, false)}}, 10, "b=0.95 a=0.6"},
		{"limit after the union", [][]KVHit{{kh("a", 0.9, false), kh("b", 0.5, false)}, {kh("c", 0.8, false), kh("d", 0.7, false)}}, 2, "a=0.9 c=0.8"},
		{"own before used", [][]KVHit{{kh("u", 0.99, true), kh("a", 0.5, false)}, {kh("b", 0.6, false)}}, 3, "b=0.6 a=0.5 u=0.99"},
		{"used fill only what own leaves", [][]KVHit{{kh("u", 0.99, true), kh("a", 0.5, false)}, {kh("b", 0.6, false)}}, 2, "b=0.6 a=0.5"},
		{"ties by key", [][]KVHit{{kh("b", 0.5, false)}, {kh("a", 0.5, false)}}, 10, "a=0.5 b=0.5"},
		{"one key in two projects is two notes", [][]KVHit{{khp("g", "a", 0.9, false)}, {kh("a", 0.8, false)}}, 10, "a@g=0.9 a=0.8"},
		{"ties by key, then project", [][]KVHit{{khp("q", "a", 0.5, false)}, {kh("a", 0.5, false)}}, 10, "a=0.5 a@q=0.5"},
		{"limit 0 joins to nothing", [][]KVHit{{kh("a", 0.9, false)}, {kh("u", 0.8, true)}}, 0, ""},
		{"one list as it came", [][]KVHit{{kh("b", 0.2, false), kh("u", 0.9, true), kh("a", 0.8, false)}}, 1, "b=0.2 u=0.9 a=0.8"},
	} {
		got := joinKVHits(c.lists, c.limit)
		if s := scoresText(got); s != c.want {
			t.Errorf("%s: %q, want %q", c.name, s, c.want)
		}
		if got == nil {
			t.Errorf("%s: nil answer", c.name)
		}
	}
	if got := joinKVHits([][]KVHit{{}, {}}, 5); got == nil || len(got) != 0 {
		t.Errorf("two empty lists: %v, want an empty, non-nil answer", got)
	}
}

// The phrasings: blank ones dropped, an exact repeat once, the order kept; more than maxKVQueries refused.
func TestKVQueries(t *testing.T) {
	got, err := kvQueries([]string{"one", " ", "", "two", "one", "three"})
	if err != nil || strings.Join(got, "|") != "one|two|three" {
		t.Fatalf("%q %v, want one|two|three", got, err)
	}
	if got, err := kvQueries([]string{"", "  "}); err != nil || len(got) != 0 {
		t.Fatalf("blank only: %q %v, want none", got, err)
	}
	many := make([]string, maxKVQueries+1)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	if _, err := kvQueries(many[:maxKVQueries]); err != nil {
		t.Fatalf("%d phrasings: %v, want accepted", maxKVQueries, err)
	}
	if _, err := kvQueries(many); !errors.Is(err, store.ErrRefused) {
		t.Fatalf("%d phrasings: %v, want refused", len(many), err)
	}
}

// fakeEmbed is an embedder behind tei.Client's own HTTP client, no socket: each text has its vector; it counts the calls
// and the texts of the last one.
type fakeEmbed struct {
	vecs  map[string][]float32
	calls atomic.Int32
	last  atomic.Value
}

func (f *fakeEmbed) RoundTrip(r *http.Request) (*http.Response, error) {
	var in struct {
		Inputs []string `json:"inputs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return nil, err
	}
	f.calls.Add(1)
	f.last.Store(in.Inputs)
	out := make([][]float32, len(in.Inputs))
	for i, s := range in.Inputs {
		out[i] = f.vecs[s]
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}}, nil
}

func (f *fakeEmbed) client() *tei.Client {
	return &tei.Client{EmbedURL: "http://embedder", HTTP: &http.Client{Transport: f}, Attempts: 1}
}

// Notes k000..k002 lie near the phrasing "one" (angles 0.1, 0.2, 0.3 from it), k003..k005 near "two" (0.15, 0.25,
// 0.35). Searched with both, one embed call carries both texts and each note comes once at its best score, in score
// order: k000 k003 k001 k004 k002 k005, k005 at its score for "two" (cos 0.35), not for "one". The phrasing "one" alone
// is the answer KVSearch gives, unchanged.
func TestKVSearchManyJoinsThePhrasings(t *testing.T) {
	angle := []float64{0.1, 0.2, 0.3, 0.15, 0.25, 0.35}
	s, ctx := kvStore(t, 6, inP, func(i int) []float32 {
		a := angle[i]
		if i < 3 {
			return []float32{float32(math.Cos(a)), float32(math.Sin(a)), 0}
		}
		return []float32{float32(math.Sin(a)), float32(math.Cos(a)), 0}
	}, func(int) bool { return true })
	f := &fakeEmbed{vecs: map[string][]float32{"one": dim(1, 0, 0), "two": dim(0, 1, 0)}}
	s.TEI = f.client()

	got, err := s.KVSearchMany(ctx, KVSearchManyIn{Project: "P", Queries: []string{"one", "two", " "}, Limit: 6})
	if err != nil {
		t.Fatal(err)
	}
	if hitsText(got) != "k000@P k003@P k001@P k004@P k002@P k005@P" {
		t.Fatalf("joined: %q", hitsText(got))
	}
	if d := math.Abs(float64(got[5].Score) - math.Cos(0.35)); d > 1e-4 {
		t.Fatalf("k005 at %v, want its best score %v", got[5].Score, math.Cos(0.35))
	}
	if texts, _ := f.last.Load().([]string); f.calls.Load() != 1 || strings.Join(texts, "|") != "one|two" {
		t.Fatalf("%d embed calls, last %q: want one call with both phrasings", f.calls.Load(), texts)
	}

	cut, err := s.KVSearchMany(ctx, KVSearchManyIn{Project: "P", Queries: []string{"one", "two"}, Limit: 2})
	if err != nil || hitsText(cut) != "k000@P k003@P" {
		t.Fatalf("limit 2 after the union: %q %v", hitsText(cut), err)
	}

	one, err := s.KVSearch(ctx, "P", "one", "", 4, false)
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.kvSearch(ctx, kvSearchIn{project: "P", q: dim(1, 0, 0), limit: 4, page: kvFirstPage(4)})
	if err != nil || !sameHits(one, old) || hitsText(one) != "k000@P k001@P k002@P k005@P" {
		t.Fatalf("one phrasing: %q, the search before: %q (%v)", hitsText(one), hitsText(old), err)
	}
	alone, err := s.KVSearchMany(ctx, KVSearchManyIn{Project: "P", Queries: []string{"one", ""}, Limit: 4})
	if err != nil || !sameHits(alone, old) {
		t.Fatalf("one phrasing and a blank: %q, want %q (%v)", hitsText(alone), hitsText(old), err)
	}
	if _, err := s.KVSearchMany(ctx, KVSearchManyIn{Project: "P", Queries: []string{" "}}); err == nil {
		t.Fatal("no phrasing with text: want an error")
	}
}
