// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package install

import "testing"

// TestSkillFile: the skill text the caller passes, then the marker that makes the file chatlog's own; the text's own
// trailing newlines do not pile up.
func TestSkillFile(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"# made up\nbody", "# made up\nbody\n\n" + SkillMarker + "\n"},
		{"# made up\n\n\n", "# made up\n\n" + SkillMarker + "\n"},
		{"", "\n\n" + SkillMarker + "\n"},
	} {
		if got := SkillFile(c.in); got != c.want {
			t.Errorf("SkillFile(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
