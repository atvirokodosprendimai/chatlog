// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package redact

import (
	"slices"
	"testing"
)

// The logic is tested in domain; this proves the shell delegates every exported call and re-exports the constants.
func TestShellDelegates(t *testing.T) {
	type want struct {
		redacted string
		names    []string
		call     string
	}
	tests := []struct {
		name string
		in   string
		want want
	}{
		{"secret and dotenv", "cat .env API_KEY=hunter2abc", want{
			redacted: "cat .env API_KEY=" + Marker,
			names:    []string{".env"},
			call:     "[touches .env: content not recorded]",
		}},
		{"prose", "token budget is small", want{redacted: "token budget is small", call: "[touches : content not recorded]"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := String(tc.in); got != tc.want.redacted {
				t.Fatalf("String %q, want %q", got, tc.want.redacted)
			}
			names := DotenvNames(tc.in)
			if !slices.Equal(names, tc.want.names) {
				t.Fatalf("DotenvNames %q, want %q", names, tc.want.names)
			}
			if got := DotenvCall(names); got != tc.want.call {
				t.Fatalf("DotenvCall %q, want %q", got, tc.want.call)
			}
		})
	}
	if Marker != "[REDACTED]" || DotenvOutput != "[a dotenv file: content not recorded]" {
		t.Fatalf("constants changed: %q %q", Marker, DotenvOutput)
	}
}
