// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"testing"
)

// A search's limit goes to the project's own and global notes first; the used projects' notes fill what is left, so a
// used project that matches better never pushes the project's own note out.
func TestKVFindGivesTheLimitToTheProjectsOwnNotesFirst(t *testing.T) {
	ctx, s := usesFixture(t)
	usesWrite(t, s, "A", map[string]string{"fact/q": "quokka quokka quokka"})
	usesWrite(t, s, "B", map[string]string{"uses": "A", "fact/q": "a quokka among many other words in the note of B today"})
	got, err := s.KVFind(WithUses(ctx), KVFindIn{Project: "B", Query: "quokka", Prefix: "fact/", Limit: 1})
	if err != nil || len(got) != 1 || got[0].Project != "[bbbb222]" {
		t.Fatalf("limit 1: %+v %v", got, err)
	}
	got, err = s.KVFind(WithUses(ctx), KVFindIn{Project: "B", Query: "quokka", Prefix: "fact/", Limit: 2})
	if err != nil || len(got) != 2 || got[0].Project != "[bbbb222]" || got[1].Project != "[aaaa111]" {
		t.Fatalf("limit 2: own first, then the used: %+v %v", got, err)
	}
}
