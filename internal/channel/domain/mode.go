// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strconv"
	"strings"
)

// Mode is which knowledge lines a session takes: ModeAll (the default) every unscoped line and a followed scope's;
// ModeScoped only a line scoped to the session's own node. ModeScoped is the only value that narrows: the zero value and
// any other word are ModeAll.
type Mode string

const (
	ModeAll    Mode = "all"
	ModeScoped Mode = "scoped"
)

// ParseModeIn is the name of the mode note and the value read from it.
type ParseModeIn struct{ Note, Value string }

// ParseModeOut is the mode and, for a word it does not know, one line saying so.
type ParseModeOut struct {
	Mode Mode
	Warn string
}

// ParseMode reads the value of the note named Note, its first word in any case (the rest may say why). Empty is ModeAll;
// an unknown word is ModeAll too, with a warning naming the note and the value, never a stop.
func ParseMode(in ParseModeIn) ParseModeOut {
	word := strings.Fields(in.Value)
	if len(word) == 0 {
		return ParseModeOut{Mode: ModeAll}
	}
	switch m := Mode(strings.ToLower(word[0])); m {
	case ModeAll, ModeScoped:
		return ParseModeOut{Mode: m}
	}
	return ParseModeOut{Mode: ModeAll, Warn: "channel: the knowledge mode " + in.Note + " = " + strconv.Quote(in.Value) + " is not all or scoped: all is used"}
}

// OwnNodeIn is the scope role's prefix (empty: no scope role), the store's global prefix, the prefixes of the session's
// wake follow lines and the node's name.
type OwnNodeIn struct {
	ScopePrefix, GlobalPrefix string
	Follows                   []string
	Name                      string
}

// OwnNodeOut says whether the node is the session's own.
type OwnNodeOut struct{ Own bool }

// OwnNode says the session's own node is the scope Name's: a follow line that is exactly <scope><name> (a global/
// spelling or a trailing / is the same). A follow line of the whole scope, or of a path under the node, is not its own
// node. With no scope role or no name there is no node.
func OwnNode(in OwnNodeIn) OwnNodeOut {
	if in.ScopePrefix == "" || in.Name == "" {
		return OwnNodeOut{}
	}
	node := in.ScopePrefix + in.Name
	for _, p := range in.Follows {
		if strings.TrimSuffix(strings.TrimPrefix(p, in.GlobalPrefix), "/") == node {
			return OwnNodeOut{Own: true}
		}
	}
	return OwnNodeOut{}
}
