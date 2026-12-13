// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The store asks its roles (docs/system.md) of its own notes under system/ in the global scope, read once by each call
// that needs them, never cached: a read after a write sees it. What it asks: which prefixes go old and after how long
// (stale, records, stale_after), the by word of the owner (owner_by), the key of a project's uses note (uses_key), and
// the link advice text (link-advice).

// SystemNotes reads the notes under system/ of the global scope, bodies included: the input of system.Resolve. A
// project's own system/ notes are not read (docs/system.md, DEFERRED). It reads with no role: what it marks stale is
// not asked.
func (s *Store) SystemNotes(ctx context.Context) ([]system.Note, error) {
	kv, err := s.kvLast(ctx, GlobalProject, true, false, kvSel{prefixes: []string{system.Root}}, time.Time{}, false, true, system.Roles{})
	if err != nil {
		return nil, err
	}
	notes := make([]system.Note, 0, len(kv))
	for _, k := range kv {
		notes = append(notes, system.Note{Key: k.Key, Value: k.Value, Body: k.Body})
	}
	return notes, nil
}

// Roles is the store's system notes resolved: the roles its reads and its callers ask.
func (s *Store) Roles(ctx context.Context) (system.Roles, error) {
	out, err := s.RolesOut(ctx)
	return out.Roles, err
}

// RolesOut is Roles with the warnings of the resolve: a line per system note it could not use (that role reads its
// default), for a caller that logs them.
func (s *Store) RolesOut(ctx context.Context) (system.ResolveOut, error) {
	notes, err := s.SystemNotes(ctx)
	if err != nil {
		return system.ResolveOut{}, err
	}
	return system.Resolve(system.ResolveIn{Notes: notes}), nil
}

// staleRule is what makes a note without an expiry go old, the roles stale, records and stale_after read once by a
// read and asked of each of its rows: it is under a stale prefix, under no records prefix, and older than stale_after.
// With no stale prefix (the default) no note goes old this way.
type staleRule struct {
	stale, records []string
	after          time.Duration
}

func staleRuleOf(roles system.Roles) staleRule {
	return staleRule{stale: roles.List("stale"), records: roles.List("records"), after: roles.Duration("stale_after")}
}

// old says whether a note of key written age ago and without an expiry has gone old.
func (r staleRule) old(key string, age time.Duration) bool {
	return underAny(r.stale, key) && !underAny(r.records, key) && age > r.after
}

// underAny says whether key is under any of prefixes, as Roles.HasPrefix does.
func underAny(prefixes []string, key string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// usesKeyOf is the key of a project's own note that names the projects its reads reach (the role uses_key).
func usesKeyOf(roles system.Roles) string { return roles.Word("uses_key") }

// KVLinkAdvice is how many links and which, the text link-advice: the same words in the MCP text, the CLI and the
// instructions.
func KVLinkAdvice(roles system.Roles) string { return roles.Text("link-advice", nil) }
