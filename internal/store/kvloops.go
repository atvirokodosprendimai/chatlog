// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// LoopDepth is how many supersedes edges a cycle check follows from a new link's object before it gives up, so it sees
// a cycle of at most LoopDepth+1 edges counting the new one; a longer chain that comes back is not seen (the walk stays
// bounded however the notes grow).
const LoopDepth = domain.KvLoopDepth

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

// linkLoops says which added links point from a key back to itself or close a supersedes cycle: the decision is the
// domain's (KvLoops); this maps the store's links to it and back.
func linkLoops(in LoopsIn) LoopsOut {
	return loopsOut(domain.KvLoops(domain.KvLoopsIn{Add: kvLinksIn(in.Add), Live: kvLinksIn(in.Live), Depth: in.Depth}))
}
