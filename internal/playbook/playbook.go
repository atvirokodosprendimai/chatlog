// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package playbook is the one source of how chatlog is meant to be used: the first-class rule every session sees (MCP
// initialize, instructions --core, each injected digest), and a neutral example set of notes laid out under the roles.
// skill.md is the hand text of the skill (checked by docs_test.go); docs/playbook.md is the long form of the same.
package playbook

import (
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/playbook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Rule is the statement every session gets first, wherever chatlog speaks to it.
const Rule = `CHATLOG AND ITS MCP ARE A FIRST CLASS TOOL. LOSING CONTEXT IS EXPENSIVE. A TOOL CALL IS CHEAPER THAN LOST CONTEXT.
SEARCH AND WRITE THE HISTORY BEFORE YOU GUESS, AND KEEP STATE IN IT AS YOU GO.
  - Recall before answering: chat_search with the user's own words (kv_search for your notes), then say the hit's id or "nothing".
  - Write state as it happens: kv_write what you are doing, what is done and what you learned, in the same turn.
  - A hit is what was said then, not the state now: check it against the code before relying on it.
`

// FirstLine is the rule's first line, which every injection and doc must carry: tests and doctor look for it.
var FirstLine = strings.SplitN(Rule, "\n", 2)[0]

// Note is one example note of `chatlog seed`.
type Note = domain.Note

// Examples is a small, neutral example set laid out under the roles only (the notes are the pure T in
// internal/playbook/domain; this shell reads the two prefixes from the roles).
func Examples(r system.Roles) []Note {
	return domain.Examples(domain.ExamplesIn{Hooks: r.Prefix("hooks"), Situations: r.Prefix("situations")}).Notes
}
