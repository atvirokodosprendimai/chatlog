// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTurnOfPassesOverAnotherHarnessesPrompts: a user entry that opens like one of TurnIn.Machine (the system text
// machine-prefixes) is the harness's, not a prompt; with no such prefix it is the person's.
func TestTurnOfPassesOverAnotherHarnessesPrompts(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	lines := `{"type":"user","message":{"role":"user","content":"fix the build"}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"a"}}]}}
{"type":"user","message":{"role":"user","content":"Made-up harness: the job ended"}}
`
	if err := os.WriteFile(p, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		machine []string
		prompt  string
		uses    int
	}{
		{"made up prefix", []string{"Made-up harness:"}, "fix the build", 1},
		{"none", nil, "Made-up harness: the job ended", 0},
	} {
		got, err := TurnOf(TurnIn{Path: p, Machine: c.machine})
		if err != nil || !got.OK || got.Turn.Prompt != c.prompt || len(got.Turn.Uses) != c.uses {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
}
