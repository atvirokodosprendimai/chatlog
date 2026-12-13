// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package score

import (
	"github.com/atvirokodosprendimai/chatlog/internal/score/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// patternsIn maps the roles to the words the pure T decides patterns from; the notes come after they are read.
func patternsIn(r system.Roles) domain.PatternsIn {
	return domain.PatternsIn{
		MarksRole:    r.Value("score_marks"),
		SkipRole:     r.Value("score_skip"),
		Root:         system.Root,
		None:         system.None,
		MarksKey:     MarksKeyOf(r),
		SkipKey:      SkipKeyOf(r),
		GlobalPrefix: store.GlobalPrefix,
	}
}

// notesOf maps the notes read from the store to key -> value.
func notesOf(notes []store.KV) map[string]string {
	m := make(map[string]string, len(notes))
	for _, n := range notes {
		m[n.Key] = n.Value
	}
	return m
}
