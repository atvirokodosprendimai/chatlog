// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"slices"
	"testing"
)

func TestParseLift(t *testing.T) {
	for _, c := range []struct {
		name    string
		pairs   []string
		on, bad []string
	}{
		{"never on a pretool deny", []string{"hook/on/pretool/l", "on", "hook/on/pretool/l/action", "deny x", "hook/on/pretool/l/lift", "never"}, []string{"pretool/l"}, nil},
		{"recall on a pretool deny", []string{"hook/on/pretool/l", "on", "hook/on/pretool/l/action", "deny x", "hook/on/pretool/l/lift", "recall"}, []string{"pretool/l"}, nil},
		{"bogus value", []string{"hook/on/pretool/l", "on", "hook/on/pretool/l/action", "deny x", "hook/on/pretool/l/lift", "always"}, nil, []string{"hook/on/pretool/l/lift"}},
		{"on a say note", []string{"hook/on/pretool/l", "on", "hook/on/pretool/l/action", "say x", "hook/on/pretool/l/lift", "never"}, nil, []string{"hook/on/pretool/l/lift"}},
		{"on posttool", []string{"hook/on/posttool/l", "on", "hook/on/posttool/l/action", "say x", "hook/on/posttool/l/lift", "never"}, nil, []string{"hook/on/posttool/l/lift"}},
		{"on prompt", []string{"hook/on/prompt/l", "on", "hook/on/prompt/l/action", "say x", "hook/on/prompt/l/lift", "recall"}, nil, []string{"hook/on/prompt/l/lift"}},
		{"on a rag note", []string{"hook/on/pretool/l", "on", "hook/on/pretool/l/action", "rag known/", "hook/on/pretool/l/lift", "never"}, nil, []string{"hook/on/pretool/l/lift"}},
		{"on a deny rag note", []string{"hook/on/pretool/l", "on", "hook/on/pretool/l/action", "rag known/", "hook/on/pretool/l/deny", "yes", "hook/on/pretool/l/lift", "never"}, nil, []string{"hook/on/pretool/l/lift"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: kvs(c.pairs...)})
			if !slices.Equal(names(got.Notes), c.on) || !slices.Equal(got.Bad, c.bad) {
				t.Fatalf("on %v bad %v, want on %v bad %v", names(got.Notes), got.Bad, c.on, c.bad)
			}
		})
	}
}
