// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
)

// ErrNoHookServer says no server took the hook's event: nothing listens on the socket, the server has no /hook (404),
// or the connection closed before any answer (an ssh -R socket whose far end is down accepts, then closes). The caller
// then handles the event on its own store. Every other error of Hook means the server may have the event.
var ErrNoHookServer = errors.New("no chatlog server takes the hook")

// Hook forwards one hook event to the server and returns what the hook prints. It never revives a server (a hook does
// not start one) and is bounded by ctx alone: a ctx that ends after the request went out is a plain error, never
// ErrNoHookServer, so the event is not handled twice.
func (c *Client) Hook(ctx context.Context, r HookRequest) (HookAnswer, error) {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false) // the input goes as Claude Code wrote it: its '<', '>' and '&' unescaped
	if err := enc.Encode(r); err != nil {
		return HookAnswer{}, fmt.Errorf("hook request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://chatlog"+HookPath, &body)
	if err != nil {
		return HookAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.markOwn(req)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() == nil && noAnswer(err) {
			return HookAnswer{}, fmt.Errorf("%w: %v", ErrNoHookServer, err)
		}
		return HookAnswer{}, fmt.Errorf("hook: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return HookAnswer{}, fmt.Errorf("%w: %s answers 404", ErrNoHookServer, HookPath)
	case http.StatusBadRequest: // refused before any hook ran (a field an older server does not know): ours to handle
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return HookAnswer{}, fmt.Errorf("%w: %s answers 400: %s", ErrNoHookServer, HookPath, bytes.TrimSpace(msg))
	default:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return HookAnswer{}, fmt.Errorf("hook: %s: %s", resp.Status, bytes.TrimSpace(msg))
	}
	var out HookAnswer
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return HookAnswer{}, fmt.Errorf("hook answer: %w", err)
	}
	return out, nil
}

// noAnswer says the request failed before any answer could come: the dial failed, or the connection was closed or
// reset under it. net/http reports a connection the server closed before writing a byte as "server closed idle
// connection" when the transport had marked it idle (its errServerClosedIdle is not exported, so it is matched by text);
// it is the same case as an EOF here: nothing was answered.
func noAnswer(err error) bool {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		strings.Contains(err.Error(), "server closed idle connection")
}
