// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package rel names, for a note being written, the notes nearest it, so the writer links what applies in the same
// turn: a new way supersedes the old one, a solution solves its problem (internal/rel/rel_words.md says why and how).
// It is pure: which keys are watched (the role knowledge), whether the switch note (the hooks prefix + rel) turns it on,
// and the line told. A small classifier was tried for the relation itself and measured useless (docs/open.md); the
// nearest notes are the answer, the writer judges.
package rel

import (
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Budget is the bound of the whole lookup a write makes (the notes read and the nearest notes); past it a line says why.
const Budget = time.Second

// NearMax is how many nearest notes a written note is told.
const NearMax = 3

// Shelves are the key prefixes whose writes are looked up, and whose notes may be nearest (a global/ key counts under
// its bare prefix): the role knowledge. None (the default) watches nothing: the lookup is off.
func Shelves(roles system.Roles) []string { return roles.List("knowledge") }

// Watched says whether a key (as written, global/ or not) is under one of Shelves.
func Watched(roles system.Roles, key string) bool {
	return roles.HasPrefix("knowledge", strings.TrimPrefix(key, store.GlobalPrefix))
}

// Line is what the kv_write answer tells the model of one written key (pure): its nearest notes, best first, as a
// writer names them (global/ for a global note), e.g. "note/b near: note/a draft/c - link what applies"; none: says so.
func Line(roles system.Roles, key string, near []string) string {
	if len(near) == 0 {
		return key + " near: none under " + strings.Join(Shelves(roles), " ")
	}
	return key + " near: " + strings.Join(near, " ") + " - link what applies"
}

// KeyOn is the note that turns the lookup on (read for the project, global where it has none): rel under the hooks
// prefix.
func KeyOn(roles system.Roles) string { return roles.Prefix("hooks") + "rel" }

// Config is what the note says: On when the switch is on; Bad names it when its value is neither on nor off.
type Config struct {
	On  bool
	Bad []string
}

// ReadConfig reads the switch note (pure): key -> value as stored. "on" or "off", case and spaces ignored; absent or
// empty is off; another word is Bad and off.
func ReadConfig(roles system.Roles, notes map[string]string) Config {
	key := KeyOn(roles)
	switch strings.ToLower(strings.TrimSpace(notes[key])) {
	case "on":
		return Config{On: true}
	case "", "off":
		return Config{}
	}
	return Config{Bad: []string{key}}
}
