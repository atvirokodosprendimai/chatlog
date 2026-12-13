// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package rel names, for a note being written, the notes nearest it, so the writer links what applies in the same
// turn: a new way supersedes the old one, a solution solves its problem (internal/rel/rel_words.md says why and how).
// It is the thin shell: the logic (which keys are watched, whether the switch note turns it on, the line told) is the
// pure T in internal/rel/domain; translate.go maps the roles and the store's global prefix into its In. A small
// classifier was tried for the relation itself and measured useless (docs/open.md); the nearest notes are the answer,
// the writer judges.
package rel

import (
	"github.com/atvirokodosprendimai/chatlog/internal/rel/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Budget is the bound of the whole lookup a write makes (the notes read and the nearest notes); past it a line says why.
const Budget = domain.Budget

// NearMax is how many nearest notes a written note is told.
const NearMax = domain.NearMax

// Shelves are the key prefixes whose writes are looked up, and whose notes may be nearest (a global/ key counts under
// its bare prefix): the role knowledge. None (the default) watches nothing: the lookup is off.
func Shelves(roles system.Roles) []string { return shelvesOf(roles) }

// Watched says whether a key (as written, global/ or not) is under one of Shelves.
func Watched(roles system.Roles, key string) bool {
	return domain.Watched(watchedIn(roles, key)).Watched
}

// Line is what the kv_write answer tells the model of one written key: its nearest notes, best first, as a writer
// names them (global/ for a global note), e.g. "note/b near: note/a draft/c - link what applies"; none: says so.
func Line(roles system.Roles, key string, near []string) string {
	return domain.Line(lineIn(roles, key, near)).Line
}

// KeyOn is the note that turns the lookup on (read for the project, global where it has none): rel under the hooks
// prefix.
func KeyOn(roles system.Roles) string { return domain.KeyOn(keyOnIn(roles)).Key }

// Config is what the note says: On when the switch is on; Bad names it when its value is neither on nor off.
type Config = domain.Config

// ReadConfig reads the switch note: key -> value as stored. "on" or "off", case and spaces ignored; absent or empty is
// off; another word is Bad and off.
func ReadConfig(roles system.Roles, notes map[string]string) Config {
	return domain.ReadConfig(readConfigIn(roles, notes)).Config
}
