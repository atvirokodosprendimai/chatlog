// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"github.com/atvirokodosprendimai/chatlog/internal/channel/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Mode is which knowledge lines a session takes (the domain's type): ModeAll (the default) every unscoped line and a
// followed scope's; ModeScoped only a line scoped to the session's own node. A session of a scope (one island's) hears
// its own node's knowledge at once and the rest at its next wake.
type Mode = domain.Mode

const (
	ModeAll    = domain.ModeAll
	ModeScoped = domain.ModeScoped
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

// ParseMode is the domain's ParseMode over the note's name and the value read: the mode and, for a word it does not
// know, one line saying so.
func ParseMode(note, v string) (Mode, string) {
	out := domain.ParseMode(domain.ParseModeIn{Note: note, Value: v})
	return out.Mode, out.Warn
}
