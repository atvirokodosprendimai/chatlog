// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package project

import (
	"strings"
	"testing"
)

// Settle takes the cache's key for an ID's root, and leaves alone an override, an ID with no root, a nil cache and a
// root the cache does not hold.
func TestSettleTakesTheCachedKeyForTheRootOnly(t *testing.T) {
	git, older := strings.Repeat("7", 40), strings.Repeat("0", 40)
	c := memCache{"/ws/a": older, "": older, "/ws/e": ""} // "" and an empty value: only the guards keep git's key
	for name, tc := range map[string]struct {
		in    ID
		cache Cache
		want  string
	}{
		"cached root":      {ID{Key: git, Root: "/ws/a"}, c, older},
		"path key, cached": {ID{Key: "path:/ws/a", Root: "/ws/a"}, c, older},
		"root not cached":  {ID{Key: git, Root: "/ws/b"}, c, git},
		"override":         {ID{Key: "webshop", Name: "webshop", Root: "/ws/a", Env: true}, c, "webshop"},
		"no root":          {ID{Key: git}, c, git},
		"empty cached key": {ID{Key: git, Root: "/ws/e"}, c, git},
		"nil cache":        {ID{Key: git, Root: "/ws/a"}, nil, git},
	} {
		got := Settle(tc.in, tc.cache)
		if got.Key != tc.want || got.Root != tc.in.Root || got.Env != tc.in.Env {
			t.Errorf("%s: %+v, want key %s", name, got, tc.want)
		}
	}
	if len(c) != 3 || c["/ws/a"] != older {
		t.Fatalf("Settle wrote to the cache: %v", c)
	}
}
