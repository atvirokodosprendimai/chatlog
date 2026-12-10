// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package rel names, for a note being written, the notes nearest it, so the writer links what applies in the same
// turn: a new way supersedes the old one, a solution solves its problem (internal/rel/rel_words.md says why and how).
// It is pure: which keys are watched, whether the hook/rel note turns it on, and the line told. A small classifier was
// tried for the relation itself and measured useless (docs/open.md); the nearest notes are the answer, the writer judges.
package rel

import (
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Budget is the bound of the whole lookup a write makes (the notes read and the nearest notes); past it a line says why.
const Budget = time.Second

// NearMax is how many nearest notes a written note is told.
const NearMax = 3

// Shelves are the key prefixes whose writes are looked up, and whose notes may be nearest (a global/ key counts under
// its bare prefix).
var Shelves = []string{"rule/", "known/", "lesson/", "fact/"}

// shelfList is Shelves as one line says them.
var shelfList = strings.Join(Shelves, " ")

// Watched says whether a key (as written, global/ or not) is under one of Shelves.
func Watched(key string) bool {
	k := strings.TrimPrefix(key, store.GlobalPrefix)
	for _, s := range Shelves {
		if strings.HasPrefix(k, s) {
			return true
		}
	}
	return false
}

// Line is what the kv_write answer tells the model of one written key (pure): its nearest notes, best first, as a
// writer names them (global/ for a global note), e.g. "rule/b near: rule/a known/c - link what applies"; none: says so.
func Line(key string, near []string) string {
	if len(near) == 0 {
		return key + " near: none under " + shelfList
	}
	return key + " near: " + strings.Join(near, " ") + " - link what applies"
}

// KeyOn is the note that turns the lookup on (read for the project, global where it has none).
const KeyOn = "hook/rel"

// Config is what the note says: On when hook/rel is on; Bad names it when its value is neither on nor off.
type Config struct {
	On  bool
	Bad []string
}

// ReadConfig reads the note (pure): key -> value as stored. "on" or "off", case and spaces ignored; absent or empty is
// off; another word is Bad and off.
func ReadConfig(notes map[string]string) Config {
	switch strings.ToLower(strings.TrimSpace(notes[KeyOn])) {
	case "on":
		return Config{On: true}
	case "", "off":
		return Config{}
	}
	return Config{Bad: []string{KeyOn}}
}
