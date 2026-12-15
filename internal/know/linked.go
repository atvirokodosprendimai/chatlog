// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"github.com/atvirokodosprendimai/chatlog/internal/know/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// LinkedBodyMax is the most bytes of one note's body a matched situation prints; the rest is named with the call that
// reads it whole.
const LinkedBodyMax = domain.LinkedBodyMax

// ValueKey says whether a key linked to a situation is printed whole when the situation matches: a key under a
// knowledge shelf or the tools shelf (roles knowledge and tools), or its global/ form. Any other key stays a name in
// the rules: list.
func (s Shelves) ValueKey(key string) bool {
	return domain.ValueKey(domain.ValueKeyIn{Key: key, Tools: s.Roles.Prefix("tools"), Knowledge: s.Roles.List("knowledge")}).Value
}

// KeyMark is what a printed note is remembered by in a session: its key and a short hash of its value and body, so a
// changed value is printed again.
func KeyMark(e store.KV) string {
	return domain.KeyMark(domain.KeyMarkIn{Key: e.Key, Value: e.Value, Body: e.Body}).Mark
}

// LinkedIn is what LinkedValues is given: the linked notes read with their bodies, which of them this session already
// printed, and the byte cap of the block.
type LinkedIn struct {
	Rows []store.KV      // the notes linked to the matched situations, values and bodies
	Seen map[string]bool // KeyMark of each note already printed this session
	Cap  int             // bytes the printed notes may take, all together
}

// LinkedOut is the block a matched situation adds and what it printed.
type LinkedOut = domain.LinkedValuesOut

// LinkedValues is the notes linked to a matched situation printed whole, each once a session while its value stands:
// a name is not the lesson. A note already printed is left to the rules: list; one past the cap is named with the call
// that reads it, never cut silently.
func (s Shelves) LinkedValues(in LinkedIn) LinkedOut {
	return domain.LinkedValues(domain.LinkedValuesIn{
		Rows: notesOf(in.Rows), Seen: in.Seen, Cap: in.Cap,
		Tools: s.Roles.Prefix("tools"), Knowledge: s.Roles.List("knowledge"),
	})
}
