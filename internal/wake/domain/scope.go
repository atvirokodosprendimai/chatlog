// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
)

// The scope filter (scope_words.md): with the scope role set, a global note that the scope_edge word links to a scope
// node (<scope><name>) is that scope's knowledge, and a wake loads it only when one of its follow lines starts one of
// the note's nodes. A project note, a note with no scope edge, and every note while the scope role holds none, load as
// ever.

// ScopeNodesIn is the edges of one note, the scope prefix and the edge word (the roles' values), and the global prefix.
type ScopeNodesIn struct {
	Edges                         []Edge
	Scope, EdgeWord, GlobalPrefix string
}

// ScopeNodesOut is the scope nodes the edges link to, sorted, each once.
type ScopeNodesOut struct{ Nodes []string }

// ScopeNodes are the scope nodes the edges link to by the edge word: <scope><name> (a global/ spelling is the same; the
// name is the first segment after the scope prefix), sorted, each once; none while the scope prefix is empty.
func ScopeNodes(in ScopeNodesIn) ScopeNodesOut {
	if in.Scope == "" {
		return ScopeNodesOut{}
	}
	var nodes []string
	for _, e := range in.Edges {
		if e.P != in.EdgeWord {
			continue
		}
		rest, ok := strings.CutPrefix(strings.TrimPrefix(e.O, in.GlobalPrefix), in.Scope)
		name, _, _ := strings.Cut(rest, "/")
		if ok && name != "" {
			nodes = append(nodes, in.Scope+name)
		}
	}
	slices.Sort(nodes)
	return ScopeNodesOut{Nodes: slices.Compact(nodes)}
}

// FollowedIn is the wake's follow prefixes, a scope node and the global prefix.
type FollowedIn struct {
	Follows      []string
	Node         string
	GlobalPrefix string
}

// FollowedOut says one of the follow prefixes starts the node.
type FollowedOut struct{ Followed bool }

// Followed says one of the follow prefixes starts the node, as a follow line's prefix takes the keys it starts (a global/
// spelling is the same; an empty prefix follows nothing).
func Followed(in FollowedIn) FollowedOut {
	return FollowedOut{Followed: slices.ContainsFunc(in.Follows, func(p string) bool {
		p = strings.TrimPrefix(p, in.GlobalPrefix)
		return p != "" && strings.HasPrefix(in.Node, p)
	})}
}

// ScopeNote is a note the scope filter looks at: its key and whether it belongs to the global project.
type ScopeNote struct {
	Key    string
	Global bool
}

// ScopeSkipIn is the notes of a prefix, the edges out of each (keyed by its key as read and bare), the wake's follow
// prefixes, and the scope words.
type ScopeSkipIn struct {
	Notes                         []ScopeNote
	Out                           map[string][]Edge
	Follows                       []string
	Scope, EdgeWord, GlobalPrefix string
}

// ScopeSkipOut is the indexes (into Notes, in order) of the notes kept, how many were left out and the scope nodes those
// were linked to (sorted, each once).
type ScopeSkipOut struct {
	Kept    []int
	Skipped int
	Nodes   []string
}

// ScopeSkip keeps a project note; for a global note its edges are Out[key] and, when the bare key differs, Out[bare key]
// too; no scope node: kept; one node followed: kept; else it is counted as skipped and its nodes are added.
func ScopeSkip(in ScopeSkipIn) ScopeSkipOut {
	var o ScopeSkipOut
	for i, n := range in.Notes {
		if !n.Global {
			o.Kept = append(o.Kept, i)
			continue
		}
		edges := in.Out[n.Key]
		if b := bare(n.Key, in.GlobalPrefix); b != n.Key {
			edges = append(slices.Clone(edges), in.Out[b]...)
		}
		mine := ScopeNodes(ScopeNodesIn{Edges: edges, Scope: in.Scope, EdgeWord: in.EdgeWord, GlobalPrefix: in.GlobalPrefix}).Nodes
		if len(mine) == 0 || slices.ContainsFunc(mine, func(node string) bool {
			return Followed(FollowedIn{Follows: in.Follows, Node: node, GlobalPrefix: in.GlobalPrefix}).Followed
		}) {
			o.Kept = append(o.Kept, i)
			continue
		}
		o.Skipped++
		o.Nodes = append(o.Nodes, mine...)
	}
	slices.Sort(o.Nodes)
	o.Nodes = slices.Compact(o.Nodes)
	return o
}
