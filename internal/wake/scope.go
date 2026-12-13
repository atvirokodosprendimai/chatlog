// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The scope filter (scope_words.md): with the scope role set, a global note that the scope_edge word links to a scope
// node (<scope><name>) is that scope's knowledge, and a wake loads it only when one of its follow lines starts one of
// the note's nodes. A project note, a note with no scope edge, and every note while the scope role holds none, load as
// ever.

// ScopeNodes are the scope nodes the edges link to by the scope_edge word: <scope><name> (a global/ spelling is the same;
// the name is the first segment after the scope prefix), sorted, each once; none while the scope role holds none.
// Package knowpush uses it too: one scope filter for the wake and the channel.
func ScopeNodes(out []store.Edge, roles system.Roles) []string {
	scope, edge := roles.Prefix("scope"), roles.Word("scope_edge")
	if scope == "" {
		return nil
	}
	var nodes []string
	for _, e := range out {
		if e.P != edge {
			continue
		}
		rest, ok := strings.CutPrefix(strings.TrimPrefix(e.O, store.GlobalPrefix), scope)
		name, _, _ := strings.Cut(rest, "/")
		if ok && name != "" {
			nodes = append(nodes, scope+name)
		}
	}
	slices.Sort(nodes)
	return slices.Compact(nodes)
}

// Followed says one of the follow prefixes starts the node, as a follow line's prefix takes the keys it starts (a
// global/ spelling is the same; an empty prefix follows nothing).
func Followed(follows []string, node string) bool {
	return slices.ContainsFunc(follows, func(p string) bool {
		p = strings.TrimPrefix(p, store.GlobalPrefix)
		return p != "" && strings.HasPrefix(node, p)
	})
}

// scopeSkip is the notes kept, in order, how many were left out and the scope nodes those were linked to (sorted, each
// once). out holds each note's edges out, keyed by its key as read and bare (edgesOf); follows are the wake's follow
// prefixes.
func scopeSkip(notes []store.KV, out map[string][]store.Edge, follows []string, roles system.Roles) (kept []store.KV, skipped int, nodes []string) {
	for _, n := range notes {
		if n.Project != store.GlobalProject {
			kept = append(kept, n)
			continue
		}
		edges := out[n.Key]
		if b := bare(n.Key); b != n.Key {
			edges = append(slices.Clone(edges), out[b]...)
		}
		mine := ScopeNodes(edges, roles)
		if len(mine) == 0 || slices.ContainsFunc(mine, func(node string) bool { return Followed(follows, node) }) {
			kept = append(kept, n)
			continue
		}
		skipped++
		nodes = append(nodes, mine...)
	}
	slices.Sort(nodes)
	return kept, skipped, slices.Compact(nodes)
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
