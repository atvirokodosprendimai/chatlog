// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// At the sleep share the line is the checkpoint text with the line filled in: the default, or the note's own words.
func TestMeterCheckpointIsTheRolesText(t *testing.T) {
	line := "context: 130k of ~200k (65%), ~70k left; sleep at 60% (~120k)."
	for _, c := range []struct {
		name string
		in   Shelves
		want string
	}{
		{"the default text", Shelves{}, system.Defaults().Text("context-checkpoint", map[string]string{"meter": line})},
		{"a made-up text", Shelves{roles(t, "text/context-checkpoint", "MADE UP {meter} END")}, "MADE UP " + line + " END"},
		{"under the share no text", Shelves{roles(t, "text/context-checkpoint", "MADE UP {meter} END")}, ""},
	} {
		used := 130_000
		if c.want == "" {
			used, c.want = 100_000, "context: 100k of ~200k (50%), ~100k left; sleep at 60% (~120k)."
		}
		if got := c.in.Meter(used, 200_000, 0.6); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if d := (Shelves{}).Meter(130_000, 200_000, 0.6); d == line || !strings.Contains(d, line) {
		t.Errorf("the default checkpoint keeps the line and adds to it: %q", d)
	}
}
