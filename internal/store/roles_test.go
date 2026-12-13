// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// rolesIn is one case of what the store reads from its roles (docs/system.md): the system notes (made-up roles; none is
// every default), a clock, notes with their write time and expiry, and the by values a link is written with.
type rolesIn struct {
	System []system.Note
	Now    time.Time
	Notes  []rolesNote
	By     []string
}

type rolesNote struct {
	Key     string
	Written time.Time
	Expires time.Time // zero: none
}

// rolesOut is what the store makes of them: the stale keys, the by values a link takes and refuses, the by order a read
// ranks, the uses note's key, the link advice and the predicate meanings.
type rolesOut struct {
	Stale      []string
	ByAccepted []string
	ByRefused  []string
	ByRank     []string
	UsesKey    string
	LinkAdvice string
	Predicates []string
}

func storeRoles(in rolesIn) rolesOut {
	roles := system.Resolve(system.ResolveIn{Notes: in.System}).Roles
	out := rolesOut{ByRank: kvByRank(roles), UsesKey: usesKeyOf(roles), LinkAdvice: KVLinkAdvice(roles),
		Predicates: strings.Split(KVPredicateHelp("\n"), "\n")}
	for _, n := range in.Notes {
		e, exp := KV{Key: n.Key, Time: n.Written}, ""
		if !n.Expires.IsZero() {
			exp = n.Expires.UTC().Format(kvStamp)
		}
		e.mark(in.Now, exp, staleRuleOf(roles))
		if e.Stale {
			out.Stale = append(out.Stale, n.Key)
		}
	}
	for _, b := range in.By {
		if kvLinkShape(Link{S: "a0/x", P: "see_also", O: "b0/y", By: b}, roles) == nil {
			out.ByAccepted = append(out.ByAccepted, b)
		} else {
			out.ByRefused = append(out.ByRefused, b)
		}
	}
	return out
}

func TestStoreReadsItsRoles(t *testing.T) {
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	notes := []rolesNote{
		{Key: "a0/x", Written: now.Add(-3 * time.Hour)},
		{Key: "a0/done/y", Written: now.Add(-3 * time.Hour)},
		{Key: "b0/z", Written: now.Add(-time.Hour)},
		{Key: "b0/edge", Written: now.Add(-2 * time.Hour)}, // exactly stale_after: not yet old
		{Key: "a0/done/old", Written: now.Add(-30 * 24 * time.Hour)},
		{Key: "c0/w", Written: now.Add(-30 * 24 * time.Hour)},
		{Key: "c0/e", Written: now.Add(-3 * time.Hour), Expires: now.Add(-time.Hour)},
	}
	by := []string{"owner", "boss", "me", "src", "m", ""}
	predicates := []string{
		"affects (A changes B)",
		"blocked_by (A waits on B)",
		"fixed_by (the older name of solved_by, read as the same relation)",
		"decided_by (whose word decided A (chat:<id>, a person's key))",
		"applies_to (A is about B (its scope))",
		"supersedes (A replaces the older B)",
		"see_also (related, nothing stronger fits)",
		"problem_of (a problem -> the situation, place or class it belongs to)",
		"solved_by (a problem -> its solution (a note, file:line, a commit))",
		"uses (A depends on what B holds (a node -> a node), walked like any link)",
		"docs (A's documentation: a file path in a project (app/README.md), shown, never walked into)",
	}
	advice := "Link few and exact: 2-3 links per note, each one a recall would follow (a problem: problem_of + solved_by; a decision: decided_by + applies_to)."
	for _, c := range []struct {
		name string
		in   rolesIn
		want rolesOut
	}{
		{"no notes: nothing goes old but by expiry, the general owner word, the general uses key and advice",
			rolesIn{Now: now, Notes: notes, By: by},
			rolesOut{Stale: []string{"c0/e"}, ByAccepted: []string{"owner", "me", "src", ""}, ByRefused: []string{"boss", "m"},
				ByRank: []string{"owner", "src", "me"}, UsesKey: "uses", LinkAdvice: advice, Predicates: predicates}},
		{"made-up roles: their shelves go old after their age, records never, their owner word first, their uses key and advice",
			rolesIn{System: []system.Note{
				{Key: "system/stale", Value: "a0/ b0/"},
				{Key: "system/records", Value: "a0/done/"},
				{Key: "system/stale_after", Value: "2h"},
				{Key: "system/owner_by", Value: "boss"},
				{Key: "system/uses_key", Value: "reads"},
				{Key: "system/text/link-advice", Value: "made-up advice", Body: "Link the made-up way."},
			}, Now: now, Notes: notes, By: by},
			rolesOut{Stale: []string{"a0/x", "c0/e"}, ByAccepted: []string{"boss", "me", "src", ""}, ByRefused: []string{"owner", "m"},
				ByRank: []string{"boss", "src", "me"}, UsesKey: "reads", LinkAdvice: "Link the made-up way.", Predicates: predicates}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := storeRoles(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
