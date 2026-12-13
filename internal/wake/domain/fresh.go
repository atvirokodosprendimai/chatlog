// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the wake: the decisions that read plain values (the list entry options, the
// freshness filter, the scope filter, the reminder text, the path and page cuts). It imports only the standard allowlist;
// the store, the roles, the clock and the files stay in the shell (internal/wake), which maps its values to the In
// structs here and the Out structs back.
package domain

import (
	"fmt"
	"strings"
	"time"
)

// Filter is a listed prefix entry's options: the freshness filter (a key is loaded when it was written within Fresh of the
// wake, or is linked, either way, to a key under one of Linked) and the read mode Heads (each kept key's head, its set
// value, without its body). The zero Filter loads the prefix whole. Heads takes no key out, so On does not count it.
type Filter struct {
	Fresh  time.Duration
	Linked []string // global/ trimmed: a link's end is compared bare
	Heads  bool
}

// On says the filter takes something out.
func (f Filter) On() bool { return f.Fresh > 0 || len(f.Linked) > 0 }

// ParsePrefixIn is a wake list prefix entry and the spelling of the global project's key prefix.
type ParsePrefixIn struct {
	Entry        string
	GlobalPrefix string
}

// ParsePrefixOut is the prefix and its options; Err is the refusal text (and nothing else is set) when the entry is bad.
type ParsePrefixOut struct {
	Prefix string
	Filter Filter
	Err    string
}

// ParsePrefix reads a wake list prefix entry: the prefix, then optional `heads` (the bare word), `fresh=<age>` (a Go
// duration: 72h, 90m) and `linked=<prefix>,<prefix>`. A plain prefix has the zero Filter; no prefix, another option (heads
// with a value too), an age that is not one or not above zero, or an empty linked list is an error.
func ParsePrefix(in ParsePrefixIn) ParsePrefixOut {
	fields := strings.Fields(in.Entry)
	if len(fields) == 0 {
		return ParsePrefixOut{Err: "no prefix"}
	}
	var f Filter
	for _, opt := range fields[1:] {
		if opt == "heads" {
			f.Heads = true
			continue
		}
		name, val, _ := strings.Cut(opt, "=")
		switch name {
		case "fresh":
			d, err := time.ParseDuration(val)
			if err != nil || d <= 0 {
				return ParsePrefixOut{Err: fmt.Sprintf("fresh=%s: an age above zero, as 72h or 90m", val)}
			}
			f.Fresh = d
		case "linked":
			for _, p := range strings.Split(val, ",") {
				if p != "" {
					f.Linked = append(f.Linked, bare(p, in.GlobalPrefix))
				}
			}
			if len(f.Linked) == 0 {
				return ParsePrefixOut{Err: "linked= names one or more prefixes, as now/,waits/"}
			}
		default:
			return ParsePrefixOut{Err: fmt.Sprintf("%q: a prefix takes only heads, fresh=<age> and linked=<prefixes>", opt)}
		}
	}
	return ParsePrefixOut{Prefix: fields[0], Filter: f}
}

// bare is a key or prefix without the global prefix: a global link's subject is stored so, and its object may be written
// either way.
func bare(k, globalPrefix string) string { return strings.TrimPrefix(k, globalPrefix) }

// Edge is one link of a note: subject, predicate, object.
type Edge struct{ S, P, O string }

// Note is a note's key and the time it was written.
type Note struct {
	Key  string
	Time time.Time
}

// KeepFreshIn is the notes a prefix read, the edges out of each (Out, keyed by the key as read and bare) and into each
// (Into), the filter and the wake's time.
type KeepFreshIn struct {
	Notes        []Note
	Out, Into    map[string][]Edge
	Filter       Filter
	Now          time.Time
	GlobalPrefix string
}

// KeepFreshOut is the indexes (into Notes, in order) of the notes the filter keeps.
type KeepFreshOut struct{ Kept []int }

// KeepFresh keeps a note written at most Filter.Fresh before Now, or with an edge out of it (its object) or into it (its
// subject) whose other end, bare, starts with one of Filter.Linked.
func KeepFresh(in KeepFreshIn) KeepFreshOut {
	var kept []int
	for i, n := range in.Notes {
		if (in.Filter.Fresh > 0 && in.Now.Sub(n.Time) <= in.Filter.Fresh) || linkedTo(n.Key, in.Out, in.Into, in.Filter.Linked, in.GlobalPrefix) {
			kept = append(kept, i)
		}
	}
	return KeepFreshOut{Kept: kept}
}

// linkedTo says key, as read or bare, has an edge either way to a key under one of prefixes.
func linkedTo(key string, out, into map[string][]Edge, prefixes []string, globalPrefix string) bool {
	under := func(other string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(bare(other, globalPrefix), p) {
				return true
			}
		}
		return false
	}
	for _, k := range []string{key, bare(key, globalPrefix)} {
		for _, e := range out[k] {
			if under(e.O) {
				return true
			}
		}
		for _, e := range into[k] {
			if under(e.S) {
				return true
			}
		}
	}
	return false
}
