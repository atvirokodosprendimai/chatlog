// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"fmt"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// The scope filter (scope_words.md): with the scope role set, a global note that the scope_edge word links to a scope
// node (<scope><name>) is that scope's knowledge, and a wake loads it only when one of its follow lines starts one of
// the note's nodes. A project note, a note with no scope edge, and every note while the scope role holds none, load as
// ever.

// ScopeNodes are the scope nodes the edges link to by the scope_edge word: <scope><name> (a global/ spelling is the same;
// the name is the first segment after the scope prefix), sorted, each once; none while the scope role holds none.
// Package knowpush uses it too: one scope filter for the wake and the channel.
func ScopeNodes(out []store.Edge, roles system.Roles) []string {
	return domain.ScopeNodes(domain.ScopeNodesIn{Edges: domainEdges(out), Scope: roles.Prefix("scope"), EdgeWord: roles.Word("scope_edge"), GlobalPrefix: store.GlobalPrefix}).Nodes
}

// Followed says one of the follow prefixes starts the node, as a follow line's prefix takes the keys it starts (a
// global/ spelling is the same; an empty prefix follows nothing).
func Followed(follows []string, node string) bool {
	return domain.Followed(domain.FollowedIn{Follows: follows, Node: node, GlobalPrefix: store.GlobalPrefix}).Followed
}

// scopeSkip is the notes kept, in order, how many were left out and the scope nodes those were linked to (sorted, each
// once). out holds each note's edges out, keyed by its key as read and bare (edgesOf); follows are the wake's follow
// prefixes.
func scopeSkip(notes []store.KV, out map[string][]store.Edge, follows []string, roles system.Roles) (kept []store.KV, skipped int, nodes []string) {
	res := domain.ScopeSkip(scopeSkipIn(notes, out, follows, roles))
	return pick(notes, res.Kept), res.Skipped, res.Nodes
}

// leaveOutScopes drops from p the global scope notes this wake does not follow: the edges of its global notes are read
// in batches (none while the scope role holds none, or p holds no global note), and p is left as it was when nothing is
// dropped.
func (b *layerBuilder) leaveOutScopes(ctx context.Context, p *Prefix) error {
	if b.in.Roles.Prefix("scope") == "" {
		return nil
	}
	var global []store.KV
	for _, n := range p.Notes {
		if n.Project == store.GlobalProject {
			global = append(global, n)
		}
	}
	if len(global) == 0 {
		return nil
	}
	out, _, err := edgesOf(ctx, b.st, b.in.Project, global)
	if err != nil {
		return err
	}
	if kept, skipped, nodes := scopeSkip(p.Notes, out, b.follows, b.in.Roles); skipped > 0 {
		p.Notes, p.ScopeSkipped, p.Scopes = kept, skipped, nodes
	}
	return nil
}

// scopesLeft is what a dump and an outline say of the scope notes a prefix left out, "" when it left none.
func (p Prefix) scopesLeft() string {
	if p.ScopeSkipped == 0 {
		return ""
	}
	return fmt.Sprintf("; %d scope notes left out (%s not followed: a wake follow line that starts the node brings them)", p.ScopeSkipped, strings.Join(p.Scopes, ", "))
}
