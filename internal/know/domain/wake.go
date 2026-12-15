// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// An event situation (docs/wake.md): <sit><g>/on/<n> is a regex that must match the whole SessionStart source.
// Firing writes <sit><g>/armed into the project's notes; from then the situation is owed on every prompt until
// <sit><g>/done is written later than it. A situation without an on/ key is not sticky and has no such state.

// On is one event pattern of a situation.
type On struct {
	Group string
	RX    *regexp.Regexp
}

// Arm is an owed situation: the source of the event that armed it and when.
type Arm struct {
	Group   string
	Source  string
	Since   time.Time
	Session string // the session segment whose done key finishes it ("" = the legacy per-project key)
}

// ArmValueIn is the source of the event and the time it fired.
type ArmValueIn struct {
	Source string
	At     time.Time
}

// ArmValueOut is what the hook writes to the armed key.
type ArmValueOut struct{ Value string }

// ArmValue is the source and the time, to the nanosecond, so a second event with the same source is a new value.
func ArmValue(in ArmValueIn) ArmValueOut {
	return ArmValueOut{Value: in.Source + " " + in.At.UTC().Format(time.RFC3339Nano)}
}

// ParseOnsOut is the event patterns in key order; Bad as in ParseSigsOut.
type ParseOnsOut struct {
	Ons []On
	Bad []string
}

// ParseOns reads the event patterns (<sit><g>/on/<n>) out of the notes. A pattern must match the whole source.
func ParseOns(in ParseIn) ParseOnsOut {
	var out ParseOnsOut
	onKey := groupKey(in.Sit, `on/[^/]+`)
	for _, e := range in.Notes {
		m := onKey.FindStringSubmatch(e.Key)
		if m == nil {
			continue
		}
		_, alone := regexp.Compile(e.Value) // alone first: a value that closes its own group would escape the whole-source wrapper
		rx, err := regexp.Compile(`^(?:` + e.Value + `)$`)
		if alone != nil || err != nil || strings.TrimSpace(e.Value) == "" {
			out.Bad = append(out.Bad, e.Key)
			continue
		}
		out.Ons = append(out.Ons, On{m[1], rx})
	}
	return out
}

// MatchOnsIn is the event patterns and the SessionStart source.
type MatchOnsIn struct {
	Ons    []On
	Source string
}

// MatchOns returns the groups with a pattern that fits the source, each once, in key order.
func MatchOns(in MatchOnsIn) MatchOut {
	var hit []string
	for _, o := range in.Ons {
		if !slices.Contains(hit, o.Group) && o.RX.MatchString(in.Source) {
			hit = append(hit, o.Group)
		}
	}
	return MatchOut{Groups: hit}
}

// SessionSegIn is a session id as the harness gives it.
type SessionSegIn struct{ ID string }

// SessionSegOut is the segment of the id that keys a session's wake state; "" when the id cannot key one.
type SessionSegOut struct{ Seg string }

// SessionSeg is the first 8 characters of the id, lower-cased, when the id is 8 or more characters of [0-9a-fA-F-] only;
// anything else (empty, short, other characters) has none, and its wake state is the legacy per-project key. A segment
// given back is its own segment.
func SessionSeg(in SessionSegIn) SessionSegOut {
	id := strings.ToLower(in.ID)
	if len(id) < 8 {
		return SessionSegOut{}
	}
	for _, r := range id {
		if r != '-' && (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return SessionSegOut{}
		}
	}
	return SessionSegOut{Seg: id[:8]}
}

// SessionKeysIn is a situation group and the session (an id or its segment) its wake state belongs to.
type SessionKeysIn struct{ Sit, Group, Session string }

// SessionKeysOut is the armed and the done key of the group for the session: <sit><g>/armed/<S> and <sit><g>/done/<S>,
// or without /<S> when the session has no segment.
type SessionKeysOut struct{ Armed, Done string }

// SessionKeys spells the two keys of a situation's owed state for one session.
func SessionKeys(in SessionKeysIn) SessionKeysOut {
	armed, done := in.Sit+in.Group+"/armed", in.Sit+in.Group+"/done"
	if seg := SessionSeg(SessionSegIn{ID: in.Session}).Seg; seg != "" {
		armed, done = armed+"/"+seg, done+"/"+seg
	}
	return SessionKeysOut{Armed: armed, Done: done}
}

// OwedIn is the situations prefix, the notes of the project and of global (armed and done keys among them) and the
// session (an id or its segment) the question is asked for.
type OwedIn struct {
	Sit     string
	Notes   []Note
	Session string
}

// OwedOut is the armed situations that no later done finished, in key order.
type OwedOut struct{ Arms []Arm }

// Owed returns the situations armed for the session that no later done finished. Later is by the stamps the store gave
// the two writes, so two machines' clocks are never compared; the same stamp is not later. For the segment S of the
// session: <g>/armed/<S> is owed unless a later <g>/done/<S> or a later legacy <g>/done; the legacy <g>/armed (an older
// binary writes it) is owed unless a later legacy done or a later done/<S>; <g>/armed/<X> of another session is never
// owed; a session with no segment sees the legacy keys only. One Arm per group, the later row, carrying S.
func Owed(in OwedIn) OwedOut {
	seg := SessionSeg(SessionSegIn{ID: in.Session}).Seg
	legacyArmed := groupKey(in.Sit, `armed`)
	sessionArmed := groupKey(in.Sit, `armed/([^/]+)`)
	doneKey := groupKey(in.Sit, `done(?:/[^/]+)?`)
	done := map[string]time.Time{}
	for _, e := range in.Notes {
		if doneKey.MatchString(e.Key) {
			done[e.Key] = laterOf(done[e.Key], e.Time) // a done of the project and one of global (the other scope) both count
		}
	}
	var out []Arm
	for _, e := range in.Notes {
		m := legacyArmed.FindStringSubmatch(e.Key)
		if m == nil && seg != "" {
			if s := sessionArmed.FindStringSubmatch(e.Key); s != nil && s[2] == seg {
				m = s
			}
		}
		if m == nil {
			continue
		}
		fin := done[in.Sit+m[1]+"/done"]
		if seg != "" {
			fin = laterOf(fin, done[in.Sit+m[1]+"/done/"+seg])
		}
		if fin.After(e.Time) {
			continue
		}
		src, _, _ := strings.Cut(e.Value, " ")
		a := Arm{Group: m[1], Source: src, Since: e.Time, Session: seg}
		if i := slices.IndexFunc(out, func(o Arm) bool { return o.Group == a.Group }); i >= 0 { // armed in two scopes or two keys: the later row
			if a.Since.After(out[i].Since) {
				out[i] = a
			}
			continue
		}
		out = append(out, a)
	}
	return OwedOut{Arms: out}
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
