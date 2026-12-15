// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/know/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// An event situation (docs/wake.md): <situations><g>/on/<n> is a regex that must match the whole SessionStart source.
// Firing writes <situations><g>/armed into the project's notes; from then the situation is owed on every prompt until
// <situations><g>/done is written later than it. A situation without an on/ key is not sticky and has no such state.

// On is one event pattern of a situation.
type On = domain.On

// Arm is an owed situation: the source of the event that armed it and when.
type Arm = domain.Arm

// ArmedKey and DoneKey are the two keys of a situation's owed state.
func (s Shelves) ArmedKey(group string) string { return s.Sit() + group + "/armed" }
func (s Shelves) DoneKey(group string) string  { return s.Sit() + group + "/done" }

// ArmValue is what the hook writes to the armed key: the source and the time, to the nanosecond, so a second event with
// the same source is a new value.
func ArmValue(source string, at time.Time) string {
	return domain.ArmValue(domain.ArmValueIn{Source: source, At: at}).Value
}

// ParseOns reads the event patterns (<situations><g>/on/<n>) out of notes. A pattern must match the whole source; bad
// as in ParseSigs.
func (s Shelves) ParseOns(kvs []store.KV) (ons []On, bad []string) {
	out := domain.ParseOns(domain.ParseIn{Sit: s.Sit(), Notes: notesOf(kvs)})
	return out.Ons, out.Bad
}

// MatchOns returns the groups with a pattern that fits the source, each once, in key order.
func MatchOns(ons []On, source string) []string {
	return domain.MatchOns(domain.MatchOnsIn{Ons: ons, Source: source}).Groups
}

// Owed returns the armed situations that no later done finished, in key order. Later is by the stamps the store gave the
// two writes, so two machines' clocks are never compared; the same stamp is not later.
func (s Shelves) Owed(kvs []store.KV) []Arm {
	return domain.Owed(domain.OwedIn{Sit: s.Sit(), Notes: notesOf(kvs)}).Arms
}
