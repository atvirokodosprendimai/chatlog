// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the Text Embeddings client: clipping the texts, building the /embed and /rerank
// request (url and JSON body), checking what came back against what was sent, and deciding whether a failed attempt is
// sent again and after how long. It makes no HTTP call, reads no clock and touches no file; internal/tei is the shell
// that does the calls and hands it plain values.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// ErrOff is the answer when no URL is configured for the call: the step is off, not failing.
var ErrOff = errors.New("not configured")

// ClipIn is a text and the most bytes to keep.
type ClipIn struct {
	S string
	N int
}

// ClipOut is the text within N bytes.
type ClipOut struct{ S string }

// Clip returns the text within N bytes, cut on a rune boundary.
func Clip(in ClipIn) ClipOut {
	s, n := in.S, in.N
	if len(s) <= n {
		return ClipOut{S: s}
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return ClipOut{S: s[:n]}
}

// clipAll clips every text to n bytes.
func clipAll(texts []string, n int) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = Clip(ClipIn{S: t, N: n}).S
	}
	return out
}

// RequestOut is where to post and the JSON body to send.
type RequestOut struct {
	URL  string
	Body []byte
}

// EmbedRequestIn is the embedder's base URL (empty: off), the texts and the most bytes of one text to send.
type EmbedRequestIn struct {
	BaseURL  string
	Texts    []string
	MaxBytes int
}

// EmbedRequest builds the /embed request: every text clipped, truncation asked of the server. An empty BaseURL is ErrOff.
func EmbedRequest(in EmbedRequestIn) (RequestOut, error) {
	if in.BaseURL == "" {
		return RequestOut{}, fmt.Errorf("embedder %w", ErrOff)
	}
	body, err := json.Marshal(struct {
		Inputs   []string `json:"inputs"`
		Truncate bool     `json:"truncate"`
	}{clipAll(in.Texts, in.MaxBytes), true})
	if err != nil {
		return RequestOut{}, err
	}
	return RequestOut{URL: in.BaseURL + "/embed", Body: body}, nil
}

// EmbedResponseIn is the vectors the server returned and how many texts were sent.
type EmbedResponseIn struct {
	Vectors [][]float32
	Texts   int
}

// EmbedResponseOut is one vector per text, in order.
type EmbedResponseOut struct{ Vectors [][]float32 }

// EmbedResponse checks there is one vector per text sent.
func EmbedResponse(in EmbedResponseIn) (EmbedResponseOut, error) {
	if len(in.Vectors) != in.Texts {
		return EmbedResponseOut{}, fmt.Errorf("embed: %d vectors for %d texts", len(in.Vectors), in.Texts)
	}
	return EmbedResponseOut{Vectors: in.Vectors}, nil
}

// RerankRequestIn is the reranker's base URL (empty: off), the query, the texts and the most bytes of one text to send.
type RerankRequestIn struct {
	BaseURL  string
	Query    string
	Texts    []string
	MaxBytes int
}

// RerankRequest builds the /rerank request: every text clipped, truncation asked of the server. An empty BaseURL is ErrOff.
func RerankRequest(in RerankRequestIn) (RequestOut, error) {
	if in.BaseURL == "" {
		return RequestOut{}, fmt.Errorf("reranker %w", ErrOff)
	}
	body, err := json.Marshal(struct {
		Query    string   `json:"query"`
		Texts    []string `json:"texts"`
		Truncate bool     `json:"truncate"`
	}{in.Query, clipAll(in.Texts, in.MaxBytes), true})
	if err != nil {
		return RequestOut{}, err
	}
	return RequestOut{URL: in.BaseURL + "/rerank", Body: body}, nil
}

// RerankItem is one entry of the server's answer: the text's position and its score.
type RerankItem struct {
	Index int     `json:"index"`
	Score float32 `json:"score"`
}

// RerankResponseIn is the items the server returned and how many texts were sent.
type RerankResponseIn struct {
	Items []RerankItem
	Texts int
}

// RerankResponseOut is one score per text, by the text's position.
type RerankResponseOut struct{ Scores []float32 }

// RerankResponse puts each score at its text's position; the count and every index are checked.
func RerankResponse(in RerankResponseIn) (RerankResponseOut, error) {
	scores := make([]float32, in.Texts)
	if len(in.Items) != in.Texts {
		return RerankResponseOut{}, fmt.Errorf("rerank: %d scores for %d texts", len(in.Items), in.Texts)
	}
	for _, r := range in.Items {
		if r.Index < 0 || r.Index >= in.Texts {
			return RerankResponseOut{}, fmt.Errorf("rerank: index %d of %d", r.Index, in.Texts)
		}
		scores[r.Index] = r.Score
	}
	return RerankResponseOut{Scores: scores}, nil
}

// What a failed attempt leads to.
const (
	// Again sends the request once more, after the backoff.
	Again = "again"
	// Return gives up with the attempt's own error.
	Return = "return"
	// Cancel gives up with the context's error.
	Cancel = "cancel"
)

// VerdictIn describes a failed attempt: it timed out; the server answered with this status (0: it did not answer with
// one, a refused connection or a bad body); the context is done.
type VerdictIn struct {
	Timeout bool
	Status  int
	CtxDone bool
}

// VerdictOut is Again, Return or Cancel.
type VerdictOut struct{ Verdict string }

// Verdict decides what follows a failed attempt. A timeout is not sent again: the server may still be computing it and
// a resend doubles the work. A refusal below 500 is not either: the same request gets the same answer. A done context
// ends it; anything else (a refused connection, a 5xx, a bad body) is sent again.
func Verdict(in VerdictIn) VerdictOut {
	switch {
	case in.Timeout:
		return VerdictOut{Return}
	case in.Status != 0 && in.Status < 500:
		return VerdictOut{Return}
	case in.CtxDone:
		return VerdictOut{Cancel}
	}
	return VerdictOut{Again}
}

// BackoffIn is the number of the attempt about to be made, from 0.
type BackoffIn struct{ Try int }

// BackoffOut is how long to wait before it.
type BackoffOut struct{ Wait time.Duration }

// Backoff waits one second more before each retry; the first attempt does not wait.
func Backoff(in BackoffIn) BackoffOut {
	if in.Try <= 0 {
		return BackoffOut{}
	}
	return BackoffOut{Wait: time.Duration(in.Try) * time.Second}
}
