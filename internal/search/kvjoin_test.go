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

// The shell maps hits to the domain and the joined refs back: the answer holds the very notes (value and all) the
// phrasings found, never nil; the order and the cuts are tested in internal/search/domain.
func TestJoinKVHitsMapsTheNotesBack(t *testing.T) {
	for _, c := range []struct {
		name  string
		lists [][]KVHit
		limit int
		want  string
	}{
		{"one list as it came", [][]KVHit{{kh("b", 0.2, false), kh("u", 0.9, true), kh("a", 0.8, false)}}, 1, "b=0.2 u=0.9 a=0.8"},
		{"a note found twice once at its best score, own before used", [][]KVHit{{kh("a", 0.9, false), kh("b", 0.5, false), kh("u", 0.99, true)}, {kh("b", 0.8, false)}}, 3, "a=0.9 b=0.8 u=0.99"},
		{"one key in two projects is two notes", [][]KVHit{{khp("g", "a", 0.9, false)}, {kh("a", 0.8, false)}}, 10, "a@g=0.9 a=0.8"},
		{"two empty lists", [][]KVHit{{}, {}}, 5, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := joinKVHits(c.lists, c.limit)
			if got == nil {
				t.Fatal("nil answer")
			}
			if s := scoresText(got); s != c.want {
				t.Errorf("%q, want %q", s, c.want)
			}
			for _, h := range got {
				if h.Value != h.Key {
					t.Errorf("note %s lost its value: %q", h.Key, h.Value)
				}
			}
		})
	}
}

// The phrasings reach the refusal as store.ErrRefused, with the domain's text after it (the rule is tested in
// internal/search/domain).
func TestKVQueriesRefusalIsErrRefused(t *testing.T) {
	many := make([]string, 9)
	for i := range many {
		many[i] = string(rune('a' + i))
	}
	for _, c := range []struct {
		name    string
		in      []string
		wantErr bool
	}{
		{"the most phrasings", many[:8], false},
		{"one phrasing too many", many, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := kvQueries(c.in)
			if errors.Is(err, store.ErrRefused) != c.wantErr || (err != nil) != c.wantErr {
				t.Fatalf("error %v, want refused %v", err, c.wantErr)
			}
		})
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
