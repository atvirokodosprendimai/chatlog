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
	Group  string
	Source string
	Since  time.Time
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

// OwedIn is the situations prefix and the notes of the project and of global (armed and done keys among them).
type OwedIn struct {
	Sit   string
	Notes []Note
}

// OwedOut is the armed situations that no later done finished, in key order.
type OwedOut struct{ Arms []Arm }

// Owed returns the armed situations that no later done finished. Later is by the stamps the store gave the two writes,
// so two machines' clocks are never compared; the same stamp is not later.
func Owed(in OwedIn) OwedOut {
	armedKey := groupKey(in.Sit, `armed`)
	done := map[string]time.Time{}
	for _, e := range in.Notes {
		if strings.HasPrefix(e.Key, in.Sit) && strings.HasSuffix(e.Key, "/done") {
			done[e.Key] = laterOf(done[e.Key], e.Time) // a done of the project and one of global (the other scope) both count
		}
	}
	var out []Arm
	for _, e := range in.Notes {
		m := armedKey.FindStringSubmatch(e.Key)
		if m == nil {
			continue
		}
		if d, ok := done[in.Sit+m[1]+"/done"]; ok && d.After(e.Time) {
			continue
		}
		src, _, _ := strings.Cut(e.Value, " ")
		a := Arm{Group: m[1], Source: src, Since: e.Time}
		if i := slices.IndexFunc(out, func(o Arm) bool { return o.Group == a.Group }); i >= 0 { // armed in two scopes: the later row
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
