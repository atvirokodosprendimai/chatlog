// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import "strings"

// LoopDepth is how many supersedes edges a cycle check follows from a new link's object before it gives up, so it sees
// a cycle of at most LoopDepth+1 edges counting the new one; a longer chain that comes back is not seen (the walk stays
// bounded however the notes grow).
const LoopDepth = 64

// LoopsIn is one call's added links and the live supersedes edges they meet, keys as the store qualifies them (a key of
// the global notes carries global/, so one name in two scopes is two keys); Depth bounds the walk (0: LoopDepth).
type LoopsIn struct {
	Add, Live []Link
	Depth     int
}

// Loop is a refused added link, its place in LoopsIn.Add, and the path that makes it a loop, the link's subject first
// and last (A > B > A); a self edge is the path A > A.
type Loop struct {
	Link  Link
	Index int
	Path  []string
}

// Text is the path as a refusal names it: the keys joined by " > ".
func (l Loop) Text() string { return strings.Join(l.Path, " > ") }

// LoopsOut is every added link that is a loop, in the order added; none means every link may be written.
type LoopsOut struct {
	Refused []Loop
}

// linkLoops says which added links point from a key back to itself: a link of any predicate whose object is its own
// subject (no o_project), and a supersedes link whose object already leads back to its subject through supersedes
// edges, live ones and the call's earlier adds, within Depth hops. A supersedes chain that comes back says a key replaces
// itself, the same empty claim as a self edge; other predicates may go both ways. An edge into another project's key
// (o_project set) is another key and never part of a loop. Pure: no store, no clock.
func linkLoops(in LoopsIn) LoopsOut {
	depth := in.Depth
	if depth <= 0 {
		depth = LoopDepth
	}
	next := map[string][]string{}
	edge := func(l Link) {
		if l.P == KVSupersedes && l.OProject == "" && l.S != l.O {
			next[l.S] = append(next[l.S], l.O)
		}
	}
	for _, l := range in.Live {
		edge(l)
	}
	var out LoopsOut
	for i, l := range in.Add {
		switch {
		case l.OProject != "":
		case l.S == l.O:
			out.Refused = append(out.Refused, Loop{Link: l, Index: i, Path: []string{l.S, l.S}})
		case l.P == KVSupersedes:
			if back := pathTo(next, l.O, l.S, depth); back != nil {
				out.Refused = append(out.Refused, Loop{Link: l, Index: i, Path: append([]string{l.S}, back...)})
			}
		}
		edge(l)
	}
	return out
}

// pathTo walks next breadth first from from, at most depth edges, and returns the shortest path from from to to (both
// ends in it), or nil when to is not reached. from and to differ.
func pathTo(next map[string][]string, from, to string, depth int) []string {
	prev := map[string]string{from: ""}
	frontier := []string{from}
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		var more []string
		for _, k := range frontier {
			for _, n := range next[k] {
				if _, seen := prev[n]; seen {
					continue
				}
				prev[n] = k
				if n == to {
					path := []string{to}
					for p := k; p != from; p = prev[p] {
						path = append(path, p)
					}
					path = append(path, from)
					for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
						path[i], path[j] = path[j], path[i]
					}
					return path
				}
				more = append(more, n)
			}
		}
		frontier = more
	}
	return nil
}
