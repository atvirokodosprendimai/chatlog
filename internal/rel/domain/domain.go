// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/rel: over plain values (the shelf prefixes, a key, the notes read) it says
// which keys are watched, the line told of a written key, the key of the switch note and what that note says. It
// imports only strings and time (the Budget constant); the roles and the store reach it through internal/rel/translate.go.
//
// Intent: name, for a note being written, the notes nearest it. Invariants: no clock, store or roles here; every
// exported func takes one In by value and returns one Out. Promise: the same In gives the same Out.
package domain

import (
	"strings"
	"time"
)

// Budget is the bound of the whole lookup a write makes (the notes read and the nearest notes); past it a line says why.
const Budget = time.Second

// NearMax is how many nearest notes a written note is told.
const NearMax = 3

// WatchedIn is the shelf prefixes (the role knowledge), a key as written (global/ or not) and the global prefix.
type WatchedIn struct {
	Shelves      []string
	Key          string
	GlobalPrefix string
}

// WatchedOut says whether the key is under one of the shelves, its global prefix cut off.
type WatchedOut struct{ Watched bool }

// Watched says whether a key is under one of the shelves: any shelf is a prefix of the key without the global prefix.
func Watched(in WatchedIn) WatchedOut {
	bare := strings.TrimPrefix(in.Key, in.GlobalPrefix)
	for _, p := range in.Shelves {
		if strings.HasPrefix(bare, p) {
			return WatchedOut{Watched: true}
		}
	}
	return WatchedOut{}
}

// LineIn is a written key (global/ for a global note), its nearest notes best first, and the shelves told when none.
type LineIn struct {
	Key     string
	Near    []string
	Shelves []string
}

// LineOut is what the kv_write answer tells the model of the key.
type LineOut struct{ Line string }

// Line is the line of one written key: its nearest notes as a writer names them, e.g. "note/b near: note/a draft/c -
// link what applies"; none: says so.
func Line(in LineIn) LineOut {
	if len(in.Near) == 0 {
		return LineOut{Line: in.Key + " near: none under " + strings.Join(in.Shelves, " ")}
	}
	return LineOut{Line: in.Key + " near: " + strings.Join(in.Near, " ") + " - link what applies"}
}

// KeyOnIn is the hooks prefix ("" when it holds none).
type KeyOnIn struct{ HooksPrefix string }

// KeyOnOut is the key of the note that turns the lookup on.
type KeyOnOut struct{ Key string }

// KeyOn is the switch note's key: rel under the hooks prefix.
func KeyOn(in KeyOnIn) KeyOnOut { return KeyOnOut{Key: in.HooksPrefix + "rel"} }

// Config is what the note says: On when the switch is on; Bad names it when its value is neither on nor off.
type Config struct {
	On  bool
	Bad []string
}

// ReadConfigIn is the switch note's key and the notes read, key -> value as stored.
type ReadConfigIn struct {
	Key   string
	Notes map[string]string
}

// ReadConfigOut is what the switch note says.
type ReadConfigOut struct{ Config Config }

// ReadConfig reads the switch note: "on" or "off", case and spaces ignored; absent or empty is off; another word is
// Bad and off.
func ReadConfig(in ReadConfigIn) ReadConfigOut {
	switch strings.ToLower(strings.TrimSpace(in.Notes[in.Key])) {
	case "on":
		return ReadConfigOut{Config: Config{On: true}}
	case "", "off":
		return ReadConfigOut{}
	}
	return ReadConfigOut{Config: Config{Bad: []string{in.Key}}}
}
