// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
	"unicode"
)

// UsesNamesIn is the value of a project's uses note and how many names one read takes.
type UsesNamesIn struct {
	Value string
	Max   int
}

// UsesNamesOut is the names the read takes, in the note's order, and Note, a line for the names past the cap ("" when
// there are none).
type UsesNamesOut struct {
	Names []string
	Note  string
}

// UsesNames splits a uses note into its names (separated by commas or spaces) and caps them.
func UsesNames(in UsesNamesIn) UsesNamesOut {
	names := strings.FieldsFunc(in.Value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	past := max(len(names)-in.Max, 0)
	out := UsesNamesOut{Names: names[:len(names)-past]}
	if past > 0 {
		out.Note = fmt.Sprintf("+%d more names not read: a uses note reads its first %d", past, in.Max)
	}
	return out
}

// UsesPickKind is what a uses name came to.
type UsesPickKind int

// The kinds of UsesPick.
const (
	UsesKeep    UsesPickKind = iota // a project to read, beside the reader's own
	UsesSkip                        // the project itself, a scope, or a project named already
	UsesUnknown                     // a name that names no project
)

// UsesPickIn is what the lookup of one name found: refused (an ambiguous short sha, a path no root has, a name of two
// projects), or a key and whether the store knows it, and whether an earlier name gave that key (the reader's own key
// counts as named).
type UsesPickIn struct {
	Refused, Found, Seen bool
	Key                  string
}

// UsesPickOut is the kind.
type UsesPickOut struct{ Kind UsesPickKind }

// UsesPick sorts one name of a uses note.
func UsesPick(in UsesPickIn) UsesPickOut {
	switch {
	case in.Refused:
		return UsesPickOut{Kind: UsesUnknown}
	case in.Key == ProjectAll || in.Key == ProjectGlobal || in.Seen:
		return UsesPickOut{Kind: UsesSkip} // the first spelling stays
	case !in.Found:
		return UsesPickOut{Kind: UsesUnknown} // a word no project is known by
	}
	return UsesPickOut{Kind: UsesKeep}
}
