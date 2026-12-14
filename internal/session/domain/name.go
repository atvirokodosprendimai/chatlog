// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the decisions of the named sessions as pure functions: what a name may be, what a start plan is,
// what to type into tmux, which hook event acts, what is recorded, how compact-now answers. Values in, values out; the
// shell (package session) reads the files, asks tmux and the clock, and writes.
package domain

import (
	"regexp"
	"strings"
)

// NameRule says what a NAME may be, for messages.
const NameRule = "letters, digits, _ -, up to 64, the first a letter or a digit (tmux makes . and : into _, so they are not taken)"

var (
	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	idRE   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	// otherRE is a character a default name does not keep.
	otherRE = regexp.MustCompile(`[^A-Za-z0-9_-]`)
)

// ValidName says whether s may name a session (and a file in the state dir): NameRule.
func ValidName(s string) bool { return nameRE.MatchString(s) }

// ValidID says whether s is a session id as Claude Code writes one: a lowercase UUID.
func ValidID(s string) bool { return idRE.MatchString(s) }

// DefaultName is the name of a session started in dir: dir's last part, every character NameRule does not allow made
// -, the leading characters that are not a letter or a digit dropped, cut to 64; "claude" when nothing is left.
func DefaultName(dir string) string {
	n := dir
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	n = otherRE.ReplaceAllString(n, "-")
	n = strings.TrimLeftFunc(n, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	if len(n) > 64 {
		n = n[:64]
	}
	if n == "" {
		return "claude"
	}
	return n
}

// UsableName is name when it keeps NameRule, else "": a hook that must go on with a bad name goes on without one.
func UsableName(name string) string {
	if !ValidName(name) {
		return ""
	}
	return name
}
