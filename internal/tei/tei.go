// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package tei is the client of Text Embeddings Inference: /embed and /rerank over HTTP. An empty URL turns that step off.
// It is the shell: it does the HTTP calls and the waiting between them; what to send, what a reply must satisfy and
// whether a failed attempt is sent again are the pure T in internal/tei/domain.
package tei

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/tei/domain"
)

// MaxInputBytes clips what is sent. The model truncates at 8192 tokens anyway (auto_truncate), and TEI refuses a body over 2 MB.
const MaxInputBytes = 64 << 10

// RerankInputBytes clips what is reranked: a reranker with a 2048-token context holds 2048 tokens per query and text pair and does not truncate, and ~3 bytes make a token.
// shortcut: dense text (base64, hashes) can still pass 2048 tokens in 4 KB; clip by tokens if that shows up.
const RerankInputBytes = 4 << 10

// ErrOff is returned at once when no URL is configured for the call: the step is off, not failing.
var ErrOff = domain.ErrOff

// Client talks to one embedder and one reranker.
type Client struct {
	EmbedURL, RerankURL string
	HTTP                *http.Client
	Attempts            int // bounded retries of a refused connection or a 5xx; a timeout is not retried
}

// New returns a client with bounded retries.
func New(embedURL, rerankURL string) *Client {
	return &Client{EmbedURL: embedURL, RerankURL: rerankURL, HTTP: &http.Client{Timeout: 120 * time.Second}, Attempts: 3}
}

// Clip returns s within n bytes, on a rune boundary.
func Clip(s string, n int) string { return domain.Clip(domain.ClipIn{S: s, N: n}).S }

type statusError struct {
	code int
	msg  string
}

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.code, e.msg) }

func (c *Client) post(ctx context.Context, url string, body []byte, into any) error {
	var last error
	for try := 0; try < c.Attempts; try++ {
		if wait := domain.Backoff(domain.BackoffIn{Try: try}).Wait; wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		last = c.once(ctx, url, body, into)
		if last == nil {
			return nil
		}
		in := domain.VerdictIn{CtxDone: ctx.Err() != nil}
		if ne := net.Error(nil); errors.As(last, &ne) && ne.Timeout() {
			in.Timeout = true
		}
		if se, ok := last.(statusError); ok {
			in.Status = se.code
		}
		switch domain.Verdict(in).Verdict {
		case domain.Return:
			return last
		case domain.Cancel:
			return ctx.Err()
		}
	}
	return last
}

func (c *Client) once(ctx context.Context, url string, body []byte, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return statusError{resp.StatusCode, string(msg)}
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// Embed returns one vector per text, in order.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	req, err := domain.EmbedRequest(domain.EmbedRequestIn{BaseURL: c.EmbedURL, Texts: texts, MaxBytes: MaxInputBytes})
	if err != nil {
		return nil, err
	}
	var out [][]float32
	if err := c.post(ctx, req.URL, req.Body, &out); err != nil {
		return nil, err
	}
	res, err := domain.EmbedResponse(domain.EmbedResponseIn{Vectors: out, Texts: len(texts)})
	if err != nil {
		return nil, err
	}
	return res.Vectors, nil
}

// Rerank returns one score per text, by the text's position.
func (c *Client) Rerank(ctx context.Context, query string, texts []string) ([]float32, error) {
	req, err := domain.RerankRequest(domain.RerankRequestIn{BaseURL: c.RerankURL, Query: query, Texts: texts, MaxBytes: RerankInputBytes})
	if err != nil {
		return nil, err
	}
	var out []domain.RerankItem
	if err := c.post(ctx, req.URL, req.Body, &out); err != nil {
		return nil, err
	}
	res, err := domain.RerankResponse(domain.RerankResponseIn{Items: out, Texts: len(texts)})
	if err != nil {
		return nil, err
	}
	return res.Scores, nil
}
