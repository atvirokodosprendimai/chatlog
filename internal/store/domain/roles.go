// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
	"time"
)

// RoleStaleIn is the stale rule of a store (the roles stale, records and stale_after) and one note: its key and how
// long ago it was written.
type RoleStaleIn struct {
	Stale, Records []string
	After, Age     time.Duration
	Key            string
}

// RoleStaleOut says whether the note has gone old.
type RoleStaleOut struct{ Old bool }

// RoleStale says whether a note without an expiry has gone old: it is under a stale prefix, under no records prefix,
// and older than stale_after. With no stale prefix (the default) no note goes old this way.
func RoleStale(in RoleStaleIn) RoleStaleOut {
	return RoleStaleOut{Old: under1(in.Stale, in.Key) && !under1(in.Records, in.Key) && in.Age > in.After}
}

// under1 says whether key is under any of prefixes.
func under1(prefixes []string, key string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// RoleSearchIn is a search role as a caller typed it.
type RoleSearchIn struct{ Role string }

// RoleSearchOut is the role: "" for every role ("" and "any"), the column of the full-text index it is matched in,
// and Valid false for a word that is no role.
type RoleSearchOut struct {
	Role, Column string
	Valid        bool
}

// roleColumns maps a search role to the fts column it is matched in: the words are the user's, the answer is the
// assistant's text (not tool output).
var roleColumns = map[string]string{"user": "words", "assistant": "answer"}

// RoleSearch reads a search role: "" and "any" are every role, "user" and "assistant" themselves.
func RoleSearch(in RoleSearchIn) RoleSearchOut {
	if in.Role == "" || in.Role == "any" {
		return RoleSearchOut{Valid: true}
	}
	col, ok := roleColumns[in.Role]
	if !ok {
		return RoleSearchOut{}
	}
	return RoleSearchOut{Role: in.Role, Column: col, Valid: true}
}

// RoleMatchIn is the words of a query and the role they are matched in.
type RoleMatchIn struct {
	Terms []string
	Role  string
}

// RoleMatchOut is the MATCH expression.
type RoleMatchOut struct{ Match string }

// RoleMatch is the MATCH expression for the words of a query: each quoted, OR between them, in the role's column when
// there is one.
func RoleMatch(in RoleMatchIn) RoleMatchOut {
	q := make([]string, len(in.Terms))
	for i, t := range in.Terms {
		q[i] = `"` + t + `"`
	}
	m := strings.Join(q, " OR ")
	if col := roleColumns[in.Role]; col != "" {
		return RoleMatchOut{Match: "{" + col + "} : (" + m + ")"}
	}
	return RoleMatchOut{Match: m}
}
