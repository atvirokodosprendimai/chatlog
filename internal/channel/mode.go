// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"strconv"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Mode is which knowledge lines a session takes: ModeAll (the default) every unscoped line and a followed scope's;
// ModeScoped only a line scoped to the session's own node. A session of a scope (one island's) hears its own node's
// knowledge at once and the rest at its next wake.
type Mode string

const (
	ModeAll    Mode = "all"
	ModeScoped Mode = "scoped"
)

// KnowledgeModeNote is the note whose first word is the knowledge mode, under the hooks prefix: channel/knowledge/mode, a
// key of the session's project (or of a project it uses); KnowledgeModeNote with the global/ prefix is the global one.
func KnowledgeModeNote(r system.Roles) string {
	return r.Prefix("hooks") + "channel/knowledge/mode"
}

// GlobalKnowledgeModeNote is the global spelling of KnowledgeModeNote, read when no project of the session has one.
func GlobalKnowledgeModeNote(r system.Roles) string {
	return store.GlobalPrefix + KnowledgeModeNote(r)
}

// ParseMode reads the value of the note named note, its first word in any case (the rest may say why): the mode and,
// for a word it does not know, one line saying so. Empty is ModeAll; an unknown word is ModeAll too, never a stop.
func ParseMode(note, v string) (Mode, string) {
	word := strings.Fields(v)
	if len(word) == 0 {
		return ModeAll, ""
	}
	switch m := Mode(strings.ToLower(word[0])); m {
	case ModeAll, ModeScoped:
		return m, ""
	}
	return ModeAll, "channel: the knowledge mode " + note + " = " + strconv.Quote(v) + " is not all or scoped: all is used"
}

// ownNode says the session's own node is the scope name's: a follow line that is exactly <scope><name> (a global/
// spelling or a trailing / is the same). A follow line of the whole scope, or of a path under the node, is not its own
// node. With no scope role there is no node.
func ownNode(r system.Roles, follows []string, name string) bool {
	scope := r.Prefix("scope")
	if scope == "" || name == "" {
		return false
	}
	node := scope + name
	for _, p := range follows {
		if strings.TrimSuffix(strings.TrimPrefix(p, store.GlobalPrefix), "/") == node {
			return true
		}
	}
	return false
}
