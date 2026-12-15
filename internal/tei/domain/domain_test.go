// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// errText is the error's text, "" for none.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ClipIn
		want ClipOut
	}{
		{"shorter than the bound", ClipIn{"abc", 10}, ClipOut{"abc"}},
		{"exactly the bound", ClipIn{"abc", 3}, ClipOut{"abc"}},
		{"cut", ClipIn{"abcdef", 3}, ClipOut{"abc"}},
		{"cut on a rune start", ClipIn{"aébc", 3}, ClipOut{"aé"}},
		{"a cut inside a rune steps back", ClipIn{"héllo", 2}, ClipOut{"h"}},
		{"a cut inside a three-byte rune steps back to its start", ClipIn{"a€b", 3}, ClipOut{"a"}},
		{"nothing fits", ClipIn{"éé", 1}, ClipOut{""}},
		{"zero bytes", ClipIn{"abc", 0}, ClipOut{""}},
		{"empty text", ClipIn{"", 5}, ClipOut{""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Clip(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestEmbedRequest(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      EmbedRequestIn
		want    RequestOut
		wantErr string
		wantOff bool
	}{
		{name: "texts in order, truncation asked", in: EmbedRequestIn{"http://e", []string{"a", "b"}, 10},
			want: RequestOut{"http://e/embed", []byte(`{"inputs":["a","b"],"truncate":true}`)}},
		{name: "every text clipped", in: EmbedRequestIn{"http://e", []string{"abcdef", "xy"}, 3},
			want: RequestOut{"http://e/embed", []byte(`{"inputs":["abc","xy"],"truncate":true}`)}},
		{name: "a clipped rune is not split", in: EmbedRequestIn{"http://e", []string{"héllo"}, 2},
			want: RequestOut{"http://e/embed", []byte(`{"inputs":["h"],"truncate":true}`)}},
		{name: "no texts is an empty list, not null", in: EmbedRequestIn{"http://e", nil, 10},
			want: RequestOut{"http://e/embed", []byte(`{"inputs":[],"truncate":true}`)}},
		{name: "no url: the step is off", in: EmbedRequestIn{"", []string{"a"}, 10},
			wantErr: "embedder not configured", wantOff: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := EmbedRequest(c.in)
			if errText(err) != c.wantErr || errors.Is(err, ErrOff) != c.wantOff {
				t.Fatalf("error %v, want %q (off %v)", err, c.wantErr, c.wantOff)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %s, want %s %s", got.URL, got.Body, c.want.URL, c.want.Body)
			}
		})
	}
}

func TestEmbedResponse(t *testing.T) {
	two := [][]float32{{1, 0}, {0, 1}}
	for _, c := range []struct {
		name    string
		in      EmbedResponseIn
		want    EmbedResponseOut
		wantErr string
	}{
		{"one vector per text", EmbedResponseIn{two, 2}, EmbedResponseOut{two}, ""},
		{"none for none", EmbedResponseIn{nil, 0}, EmbedResponseOut{}, ""},
		{"too few", EmbedResponseIn{two[:1], 2}, EmbedResponseOut{}, "embed: 1 vectors for 2 texts"},
		{"too many", EmbedResponseIn{two, 1}, EmbedResponseOut{}, "embed: 2 vectors for 1 texts"},
		{"none for some", EmbedResponseIn{nil, 3}, EmbedResponseOut{}, "embed: 0 vectors for 3 texts"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := EmbedResponse(c.in)
			if errText(err) != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRerankRequest(t *testing.T) {
	long := strings.Repeat("wordé ", 10)
	for _, c := range []struct {
		name    string
		in      RerankRequestIn
		want    RequestOut
		wantErr string
		wantOff bool
	}{
		{name: "query and texts, truncation asked", in: RerankRequestIn{"http://r", "q", []string{"a", "b"}, 10},
			want: RequestOut{"http://r/rerank", []byte(`{"query":"q","texts":["a","b"],"truncate":true}`)}},
		{name: "every text clipped, the query is not", in: RerankRequestIn{"http://r", "a long query", []string{"abcdef"}, 3},
			want: RequestOut{"http://r/rerank", []byte(`{"query":"a long query","texts":["abc"],"truncate":true}`)}},
		{name: "a long text is clipped on a rune start", in: RerankRequestIn{"http://r", "q", []string{long}, 8},
			want: RequestOut{"http://r/rerank", []byte(`{"query":"q","texts":["wordé w"],"truncate":true}`)}},
		{name: "the query is escaped", in: RerankRequestIn{"http://r", `say "hi"`, nil, 10},
			want: RequestOut{"http://r/rerank", []byte(`{"query":"say \"hi\"","texts":[],"truncate":true}`)}},
		{name: "no url: the step is off", in: RerankRequestIn{"", "q", []string{"a"}, 10},
			wantErr: "reranker not configured", wantOff: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := RerankRequest(c.in)
			if errText(err) != c.wantErr || errors.Is(err, ErrOff) != c.wantOff {
				t.Fatalf("error %v, want %q (off %v)", err, c.wantErr, c.wantOff)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %s, want %s %s", got.URL, got.Body, c.want.URL, c.want.Body)
			}
		})
	}
}

func TestRerankResponse(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      RerankResponseIn
		want    RerankResponseOut
		wantErr string
	}{
		{"in order", RerankResponseIn{[]RerankItem{{0, 0.1}, {1, 0.9}}, 2}, RerankResponseOut{[]float32{0.1, 0.9}}, ""},
		{"out of order: a score goes to its text's position", RerankResponseIn{[]RerankItem{{2, 0.3}, {0, 0.7}, {1, 0.5}}, 3},
			RerankResponseOut{[]float32{0.7, 0.5, 0.3}}, ""},
		{"none for none", RerankResponseIn{nil, 0}, RerankResponseOut{Scores: []float32{}}, ""},
		{"too few", RerankResponseIn{[]RerankItem{{0, 1}}, 2}, RerankResponseOut{}, "rerank: 1 scores for 2 texts"},
		{"too many", RerankResponseIn{[]RerankItem{{0, 1}, {1, 1}}, 1}, RerankResponseOut{}, "rerank: 2 scores for 1 texts"},
		{"an index past the texts", RerankResponseIn{[]RerankItem{{0, 1}, {2, 1}}, 2}, RerankResponseOut{}, "rerank: index 2 of 2"},
		{"a negative index", RerankResponseIn{[]RerankItem{{-1, 1}}, 1}, RerankResponseOut{}, "rerank: index -1 of 1"},
		{"a repeated index leaves a text at zero", RerankResponseIn{[]RerankItem{{0, 0.4}, {0, 0.6}}, 2}, RerankResponseOut{[]float32{0.6, 0}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := RerankResponse(c.in)
			if errText(err) != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestVerdict(t *testing.T) {
	for _, c := range []struct {
		name string
		in   VerdictIn
		want VerdictOut
	}{
		{"a timeout is not sent again", VerdictIn{Timeout: true}, VerdictOut{Return}},
		{"a timeout wins over a done context", VerdictIn{Timeout: true, CtxDone: true}, VerdictOut{Return}},
		{"a refusal is not sent again", VerdictIn{Status: 400}, VerdictOut{Return}},
		{"a not found is not sent again", VerdictIn{Status: 404}, VerdictOut{Return}},
		{"a refusal wins over a done context", VerdictIn{Status: 413, CtxDone: true}, VerdictOut{Return}},
		{"a 499 is a refusal", VerdictIn{Status: 499}, VerdictOut{Return}},
		{"a 500 is sent again", VerdictIn{Status: 500}, VerdictOut{Again}},
		{"a 503 is sent again", VerdictIn{Status: 503}, VerdictOut{Again}},
		{"a 503 with a done context ends with the context", VerdictIn{Status: 503, CtxDone: true}, VerdictOut{Cancel}},
		{"a refused connection is sent again", VerdictIn{}, VerdictOut{Again}},
		{"a done context ends with the context", VerdictIn{CtxDone: true}, VerdictOut{Cancel}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Verdict(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	for _, c := range []struct {
		name string
		in   BackoffIn
		want BackoffOut
	}{
		{"the first attempt does not wait", BackoffIn{0}, BackoffOut{}},
		{"a negative try does not wait", BackoffIn{-1}, BackoffOut{}},
		{"the first retry waits a second", BackoffIn{1}, BackoffOut{time.Second}},
		{"the second retry waits two", BackoffIn{2}, BackoffOut{2 * time.Second}},
		{"the fifth retry waits five", BackoffIn{5}, BackoffOut{5 * time.Second}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Backoff(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
