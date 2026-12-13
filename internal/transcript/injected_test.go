// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package transcript

import (
	"slices"
	"testing"
)

// TestInjected: any origin but human is a machine's; with no origin, Claude Code's own texts and the reader's extra
// prefixes (made up here) mark the harness's entry, and nothing else does.
func TestInjected(t *testing.T) {
	more := []string{"Made-up harness says"}
	for _, c := range []struct {
		name string
		in   InjectedIn
		want bool
	}{
		{"human", InjectedIn{Text: "hello", Origin: "human", HasOrigin: true, Machine: more}, false},
		{"human, a machine text", InjectedIn{Text: "Made-up harness says hi", Origin: "human", HasOrigin: true, Machine: more}, true},
		{"any other origin", InjectedIn{Text: "hello", Origin: "something-new", HasOrigin: true}, true},
		{"scheduled", InjectedIn{Text: "hello", Scheduled: true}, true},
		{"claude code's own text", InjectedIn{Text: "Stop hook feedback: x"}, true},
		{"an extra prefix", InjectedIn{Text: "Made-up harness says hi", Machine: more}, true},
		{"no extra prefix given", InjectedIn{Text: "Made-up harness says hi"}, false},
		{"typed", InjectedIn{Text: "what changed?", Machine: more}, false},
	} {
		if got := Injected(c.in); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// TestMachinePrefixes: one prefix a line, trimmed, blank lines left out.
func TestMachinePrefixes(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"A says\n\n  B notes  \n", []string{"A says", "B notes"}},
	} {
		if got := MachinePrefixes(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}
