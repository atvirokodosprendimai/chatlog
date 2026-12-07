// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/injected.jsonl is five real main-thread user entries of one session, in this order: a background task's
// notification, a subagent's hand-back, Stop hook feedback, then two prompts the person typed ("taip", "dle turnu").
// Only paths were rewritten: jq -c 'walk(if type=="string" then gsub("Users[-/]mind";"home-u") | gsub("(?i)<the repo's
// forbidden word>";"proj") else . end)'.
func injectedLines(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/injected.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 5 {
		t.Fatalf("%d lines, want 5", len(lines))
	}
	return lines
}

// bare is the same entry as an older transcript writes it: no origin, no isMeta, so only its text can tell.
func bare(t *testing.T, line string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "origin")
	delete(m, "isMeta")
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An entry the harness injects in the person's role (a task notification, a subagent's hand-back, hook feedback) is not
// a prompt: the turn still starts at what the person typed, with every call made since.
func TestTurnStartsAtWhatThePersonTyped(t *testing.T) {
	l := injectedLines(t)
	kvRead := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__chatlog__kv_read","input":{}}]}}`
	agent := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Agent","input":{}}]}}`
	cases := []struct {
		name     string
		injected string
	}{
		{"task notification", l[0]},
		{"subagent hand-back", l[1]},
		{"stop hook feedback", l[2]},
		{"task notification, no origin", bare(t, l[0])},
		{"subagent hand-back, no origin", bare(t, l[1])},
		{"stop hook feedback, no meta", bare(t, l[2])},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok, err := LastTurn(write(t, l[3], kvRead, c.injected, agent))
			if err != nil || !ok {
				t.Fatalf("%v %v", ok, err)
			}
			var names []string
			for _, u := range got.Uses {
				names = append(names, u.Name)
			}
			if got.Prompt != "taip" || strings.Join(names, ",") != "mcp__chatlog__kv_read,Agent" {
				t.Errorf("prompt %q, calls %v: want \"taip\" and both calls", got.Prompt, names)
			}
		})
	}
	got, ok, _ := LastTurn(write(t, l[3], kvRead, l[4], agent))
	if !ok || got.Prompt != "dle turnu" || len(got.Uses) != 1 {
		t.Errorf("a typed prompt still starts a turn: %+v %v", got, ok)
	}
}
