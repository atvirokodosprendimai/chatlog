// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"errors"
	"io"
	"net"
	"net/url"
	"syscall"
	"testing"
)

// TestNoAnswerReadsEveryNoAnswerShape: each way a request can fail before any answer is no answer, whatever net/http
// wrapped it in; an error after an answer may have started is not.
func TestNoAnswerReadsEveryNoAnswerShape(t *testing.T) {
	wrap := func(err error) error { return &url.Error{Op: "Post", URL: "http://chatlog/hook", Err: err} }
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"dial refused", wrap(&net.OpError{Op: "dial", Net: "unix", Err: syscall.ECONNREFUSED}), true},
		{"eof", wrap(io.EOF), true},
		{"unexpected eof", wrap(io.ErrUnexpectedEOF), true},
		{"reset", wrap(&net.OpError{Op: "read", Net: "unix", Err: syscall.ECONNRESET}), true},
		{"broken pipe", wrap(&net.OpError{Op: "write", Net: "unix", Err: syscall.EPIPE}), true},
		{"closed idle connection", wrap(errors.New("http: server closed idle connection")), true},
		{"other error", wrap(errors.New("boom")), false},
		{"read refused", wrap(&net.OpError{Op: "read", Net: "unix", Err: errors.New("boom")}), false},
	}
	for _, tc := range cases {
		if got := noAnswer(tc.err); got != tc.want {
			t.Errorf("%s: noAnswer(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
}
