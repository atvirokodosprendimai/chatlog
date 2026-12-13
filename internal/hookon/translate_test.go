// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

// The domain keeps its own Clip (it imports no sibling): it must cut where tei.Clip cuts.
func TestTheDomainClipIsTeiClip(t *testing.T) {
	for _, c := range []struct {
		name string
		s    string
		n    int
	}{
		{"short", "abc", 10},
		{"exact", "abc", 3},
		{"ascii cut", "abcdef", 4},
		{"inside a rune", "aéb", 2},
		{"on a rune", "aéb", 3},
		{"zero", "abc", 0},
		{"empty", "", 5},
	} {
		if got, want := domain.Clip(c.s, c.n), tei.Clip(c.s, c.n); got != want {
			t.Errorf("%s: domain %q, tei %q", c.name, got, want)
		}
	}
}
