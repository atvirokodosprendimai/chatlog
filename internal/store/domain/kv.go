// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain holds the pure decisions of the chatlog store: each is a T, one In struct in, one Out struct out, no
// database, no clock (time is an argument), no outside package. internal/store is the shell: it reads the facts from
// SQLite, builds the In, calls the T and maps the Out back. This file is the kv notes' key, value, scope and time rules.
package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// KvSoft is the length a value should stay under: past it the write is kept and a warning names the key.
	KvSoft = 200
	// KvHard is the length no value may pass: the whole write is refused.
	KvHard = 500
	// KvBodyMax is the size of a body, the long text that may go with a head: over it the whole write is refused.
	KvBodyMax = 8192
	// KvDepth is how many segments, split by "/", a key may have.
	KvDepth = 5
	// KvKeyMax is the longest key in bytes.
	KvKeyMax = 128
	// KvStamp has a fixed width, so the stamps compare as text in time order; RFC3339Nano drops trailing zeros and would not.
	KvStamp = "2006-01-02T15:04:05.000000000Z"
	// KvGlobalPrefix on a key means the global scope; KvGlobalProject names that scope as a project.
	KvGlobalPrefix  = "global/"
	KvGlobalProject = "global"
	// KvAllProjects, as the project of a read, reads every project's notes.
	KvAllProjects = "*"
	// KvSpanDays bounds a span in days: 100 years, far under the 292 a time.Duration holds, so a huge number is refused, not wrapped.
	KvSpanDays = 36500
)

// KvKeyShape is an object that reads as a key (prefix/name), not a pointer: chat:<id>, alias@sha, file:line and URLs all
// hold a character it has no room for. A path such as docs/x.md has that shape too, so the shape alone does not make a key.
var KvKeyShape = regexp.MustCompile(`^[a-z]+(/[A-Za-z0-9._-]+)+$`)

// KvKeyIn is a key as stored (without global/).
type KvKeyIn struct{ Key string }

// KvKeyOut is the reason the key is refused, "" when it can be written.
type KvKeyOut struct{ Reason string }

// KvKey checks the shape of a stored key.
func KvKey(in KvKeyIn) KvKeyOut { return KvKeyOut{Reason: keyReason(in.Key)} }

func keyReason(k string) string {
	switch {
	case k == "" || len(k) > KvKeyMax:
		return fmt.Sprintf("key %q: 1 to %d bytes", k, KvKeyMax)
	case strings.ContainsAny(k, " \t\r\n"):
		return fmt.Sprintf("key %q: no spaces", k)
	case strings.Count(k, "/") >= KvDepth:
		return fmt.Sprintf("key %q: at most %d segments", k, KvDepth)
	case slices.Contains(strings.Split(k, "/"), ""):
		return fmt.Sprintf("key %q: an empty segment", k)
	}
	return ""
}

// KvValueIn is a key as the caller wrote it and the head it is set to.
type KvValueIn struct{ Key, Value string }

// KvValueOut is the reason the value is refused, "" when it can be written.
type KvValueOut struct{ Reason string }

// KvValue checks the head of a note: not empty, at most KvHard bytes, one line.
func KvValue(in KvValueIn) KvValueOut { return KvValueOut{Reason: valueReason(in.Key, in.Value)} }

func valueReason(k, v string) string {
	switch {
	case v == "":
		return fmt.Sprintf("key %q: an empty value; a key goes with del", k)
	case len(v) > KvHard:
		return fmt.Sprintf("key %q: %d bytes, over %d: keep a pointer (am:, chat:, file:line, sha), not the payload", k, len(v), KvHard)
	case strings.ContainsAny(v, "\r\n"):
		return fmt.Sprintf("key %q: one line", k)
	}
	return ""
}

// KvScopeIn is a key as a caller wrote it and the caller's own project, already a key or KvGlobalProject.
type KvScopeIn struct{ Project, Key string }

// KvScopeOut is the project column the note lives under and the key as stored.
type KvScopeOut struct{ Col, Stored string }

// KvScope splits a key as a caller wrote it: a key under global/ lives in the global column with the prefix dropped.
func KvScope(in KvScopeIn) KvScopeOut {
	if k, ok := strings.CutPrefix(in.Key, KvGlobalPrefix); ok {
		return KvScopeOut{Stored: k}
	}
	return KvScopeOut{Col: colOf(in.Project), Stored: in.Key}
}

// KvColIn is a project as a key or KvGlobalProject.
type KvColIn struct{ Project string }

// KvColOut is the value of the project column: global is stored as "".
type KvColOut struct{ Col string }

// KvCol is the value of the project column for a project key.
func KvCol(in KvColIn) KvColOut { return KvColOut{Col: colOf(in.Project)} }

func colOf(project string) string {
	if project == KvGlobalProject {
		return ""
	}
	return project
}

// KvScopeKeyOut names where a key lands: its project column and its stored key, so one note has one name.
type KvScopeKeyOut struct{ Key string }

// KvScopeKey is KvScope as one comparable string.
func KvScopeKey(in KvScopeIn) KvScopeKeyOut { return KvScopeKeyOut{Key: scopeKey(in.Project, in.Key)} }

func scopeKey(project, key string) string {
	s := KvScope(KvScopeIn{Project: project, Key: key})
	return s.Col + "\x00" + s.Stored
}

// KvWhenIn is a span or an RFC3339 time, the moment it counts from, and the direction.
type KvWhenIn struct {
	V       string
	Now     time.Time
	Forward bool
}

// KvWhenOut is the moment, or Err, the refusal text, when V is none.
type KvWhenOut struct {
	T   time.Time
	Err string
}

// KvWhen reads a moment given as a span ("12h", "7d") from Now, forward or back, or as an RFC3339 time. A span back from
// now is positive and at most KvSpanDays; going forward a span of zero or less parses and the caller says it is not in the future.
func KvWhen(in KvWhenIn) KvWhenOut {
	v := in.V
	bad := KvWhenOut{Err: fmt.Sprintf("%q is not a span (12h, 7d) or an RFC3339 time", v)}
	var span time.Duration
	if d, ok := strings.CutSuffix(v, "d"); ok {
		n, err := strconv.Atoi(d)
		if err != nil {
			return bad
		}
		if n > KvSpanDays || n < -KvSpanDays {
			return KvWhenOut{Err: fmt.Sprintf("%q is over %d days", v, KvSpanDays)}
		}
		span = time.Duration(n) * 24 * time.Hour
	} else if dur, err := time.ParseDuration(v); err == nil {
		span = dur
	} else if t, err := time.Parse(time.RFC3339, v); err == nil {
		return KvWhenOut{T: t}
	} else {
		return bad
	}
	if in.Forward {
		return KvWhenOut{T: in.Now.Add(span)}
	}
	if span <= 0 {
		return KvWhenOut{Err: fmt.Sprintf("%q: a span back from now is positive", v)}
	}
	return KvWhenOut{T: in.Now.Add(-span)}
}

// KvExpiryIn is an expiry of key Key as written, read against Now.
type KvExpiryIn struct {
	Key, V string
	Now    time.Time
}

// KvExpiryOut is the stored stamp, or the Reason the expiry is refused.
type KvExpiryOut struct{ Stamp, Reason string }

// KvExpiry reads an expiry as a span from now ("12h", "7d") or as an RFC3339 time, and refuses one not in the future.
func KvExpiry(in KvExpiryIn) KvExpiryOut {
	w := KvWhen(KvWhenIn{V: in.V, Now: in.Now, Forward: true})
	if w.Err != "" {
		return KvExpiryOut{Reason: fmt.Sprintf("expires.%s: %s", in.Key, w.Err)}
	}
	if !w.T.After(in.Now) {
		return KvExpiryOut{Reason: fmt.Sprintf("expires.%s: %q is not in the future", in.Key, in.V)}
	}
	return KvExpiryOut{Stamp: w.T.UTC().Format(KvStamp)}
}

// KvAgeIn is a duration.
type KvAgeIn struct{ D time.Duration }

// KvAgeOut is the duration in one short unit.
type KvAgeOut struct{ Text string }

// KvAge is a duration in one short unit: seconds under a minute, minutes under an hour, hours under two days, then days.
func KvAge(in KvAgeIn) KvAgeOut { return KvAgeOut{Text: ageOf(in.D)} }

func ageOf(d time.Duration) string {
	switch d = max(d, 0); {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// KvMarkIn is a note as a read found it: when it was written, the expiry stamp stored with it, whether it is a delete, the
// size of its body, and whether the roles' stale rule (a stale prefix past stale_after) calls it old.
type KvMarkIn struct {
	Ref, Time time.Time
	Expires   string
	Deleted   bool
	BodyLen   int
	RuleStale bool
}

// KvMarkOut is Age, HasBody, ExpiresAt (nil when the note has no readable expiry) and Stale. Stale is meant only for a
// note that is not a delete: a deleted note is not stale, it is history.
type KvMarkOut struct {
	HasBody   bool
	Age       string
	ExpiresAt *time.Time
	Stale     bool
}

// KvMark says how a note reads as of Ref. A note with an expiry is stale once it has passed; one without follows its prefix.
func KvMark(in KvMarkIn) KvMarkOut {
	out := KvMarkOut{HasBody: in.BodyLen > 0, Age: ageOf(in.Ref.Sub(in.Time))}
	if in.Expires != "" {
		if t, err := time.Parse(KvStamp, in.Expires); err == nil {
			out.ExpiresAt = &t
		}
	}
	if in.Deleted {
		return out
	}
	if out.ExpiresAt != nil {
		out.Stale = in.Ref.After(*out.ExpiresAt)
		return out
	}
	out.Stale = in.RuleStale
	return out
}

// KvSplitIn is keys or prefixes as a caller wrote them.
type KvSplitIn struct{ Names []string }

// KvSplitOut separates the names under global/ from the others. Global keeps them as written, Stripped without the prefix.
type KvSplitOut struct{ Plain, Global, Stripped []string }

// KvSplitGlobal sorts names into the global scope and the project's, keeping the order.
func KvSplitGlobal(in KvSplitIn) KvSplitOut {
	var out KvSplitOut
	for _, k := range in.Names {
		if g, ok := strings.CutPrefix(k, KvGlobalPrefix); ok {
			out.Global = append(out.Global, k)
			out.Stripped = append(out.Stripped, g)
		} else {
			out.Plain = append(out.Plain, k)
		}
	}
	return out
}
