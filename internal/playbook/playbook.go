// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package playbook is the one source of how chatlog is meant to be used: the first-class rule every session sees (MCP
// initialize, instructions --core, each injected digest), and a neutral example set of notes laid out under the roles.
// skill.md is the hand text of the skill (checked by docs_test.go); docs/playbook.md is the long form of the same.
package playbook

import (
	"strings"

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
type Note struct{ Key, Value string }

// Examples is a small, neutral example set laid out under the roles only: one always-on line under the hooks prefix,
// one situation (its signature and its words) under the situations prefix, and one check rule. Each says it is an
// example to replace or delete; none names a shelf of the user's own notes.
func Examples(r system.Roles) []Note {
	hooks, sit := r.Prefix("hooks"), r.Prefix("situations")
	return []Note{
		{hooks + "prompt/01", "EXAMPLE of an always-on line: every key under " + hooks + "prompt/ is printed with each prompt; replace this value with your own rule, or del the key"},
		{sit + "ask-first", "EXAMPLE situation: a force push, a drop or an rm -rf | stop, say what it will touch, and wait for the user's word"},
		{sit + "ask-first/sig/1", `Bash :: git +push .*(--force|-f\b)|\brm +-rf\b|\bdrop +(table|database)\b`},
		{sit + "ask-first/words/1", `force.?push|\bdrop +(the +)?(table|database)\b|\brm +-rf\b`},
		{hooks + "check/rule/01", `Bash :: (^|[|;&]\s*)(cat|head|tail)\s+[^|;&]*\.(go|py|js|ts|md|ya?ml|json)\b :: a file was read through the shell: use the file-reading tool (an example rule; edit or del it)`},
	}
}
