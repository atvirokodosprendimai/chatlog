// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// keyShapeRE is an object that reads as a key (prefix/name), not a pointer: chat:<id>, alias@sha, file:line and URLs all
// hold a character it has no room for.
var keyShapeRE = regexp.MustCompile(`^[a-z]+(/[A-Za-z0-9._-]+)+$`)

// The fixes a dangling edge gets.
const (
	FixRepoint = "repoint"
	FixDelete  = "delete"
)

// DanglingFix is one edge with an end that is no live key, and what to do with it: repoint (New is the edge with that end
// on a live key), or delete.
type DanglingFix struct {
	store.Link
	Fix string
	New store.Link
}

// DangleIn is the live keys, each with the rid of its last row (a larger rid is a newer write), and the edges to judge.
type DangleIn struct {
	Live  map[string]int64
	Edges []store.Link
}

// Dangle returns, in the order of the edges and once each, the edges whose subject is no live key or whose object reads
// as a key and is no live key, each with its fix: a missing global/X whose X is live is repointed to X; a missing key
// whose family (stemOf) has a live member is repointed to the newest of them; anything else is deleted. A repoint that
// would point under NeverTarget or at the other end itself is a delete.
func Dangle(in DangleIn) []DanglingFix {
	newest := map[string]string{}
	for k, rid := range in.Live {
		if hasPrefix(k, familyNever) {
			continue
		}
		s := stemOf(k)
		if cur, ok := newest[s]; !ok || rid > in.Live[cur] || (rid == in.Live[cur] && k > cur) {
			newest[s] = k
		}
	}
	live := func(k string) bool { _, ok := in.Live[k]; return ok }
	to := func(k string) string {
		if g, ok := strings.CutPrefix(k, store.GlobalPrefix); ok && live(g) {
			return g
		}
		return newest[stemOf(k)]
	}
	var out []DanglingFix
	seen := map[store.Link]bool{}
	for _, l := range in.Edges {
		sGone := !live(l.S)
		oGone := keyShapeRE.MatchString(l.O) && !live(l.O)
		if seen[l] || !(sGone || oGone) {
			continue
		}
		seen[l] = true
		f := DanglingFix{Link: l, Fix: FixDelete}
		s, o := l.S, l.O
		if sGone {
			s = to(l.S)
		}
		if oGone {
			o = to(l.O)
		}
		if s != "" && o != "" && s != o && !hasPrefix(o, NeverTarget) {
			f.Fix, f.New = FixRepoint, store.Link{S: s, P: l.P, O: o}
		}
		out = append(out, f)
	}
	return out
}

// DanglingIn is one look at the edges of Project: Apply writes the fixes (delete every dangling edge, add each repointed
// one) in one KVLink call; without it the fixes are only printed.
type DanglingIn struct {
	Store   Notes
	Project string
	Apply   bool
	Out     io.Writer
}

// DanglingOut is the fixes found.
type DanglingOut struct {
	Fixes            []DanglingFix
	Repoint, Deleted int
}

// Dangling reads the live keys (one KVHeads) and their edges out and in (KVEdges per edgesChunk keys), prints each
// dangling edge with its fix, and with Apply writes them.
func Dangling(ctx context.Context, in DanglingIn) (DanglingOut, error) {
	var out DanglingOut
	heads, err := in.Store.KVHeads(ctx, in.Project, "")
	if err != nil {
		return out, err
	}
	dl := DangleIn{Live: make(map[string]int64, len(heads))}
	for _, h := range heads {
		dl.Live[h.Key] = h.Rid
	}
	for i := 0; i < len(heads); i += edgesChunk {
		var keys []string
		for _, h := range heads[i:min(i+edgesChunk, len(heads))] {
			keys = append(keys, h.Key)
		}
		eo, ei, err := in.Store.KVEdges(ctx, in.Project, keys, time.Time{})
		if err != nil {
			return out, err
		}
		for _, k := range keys {
			for _, e := range eo[k] {
				dl.Edges = append(dl.Edges, store.Link{S: k, P: e.P, O: e.O})
			}
			for _, e := range ei[k] {
				dl.Edges = append(dl.Edges, store.Link{S: e.S, P: e.P, O: k})
			}
		}
	}
	out.Fixes = Dangle(dl)
	var add, del []store.Link
	for _, f := range out.Fixes {
		del = append(del, f.Link)
		if f.Fix != FixRepoint {
			out.Deleted++
			continue
		}
		out.Repoint++
		add = append(add, f.New)
	}
	fmt.Fprintf(in.Out, "dangling %d: repoint %d, delete %d\n", len(out.Fixes), out.Repoint, out.Deleted)
	for _, f := range out.Fixes {
		fmt.Fprintf(in.Out, "%s\t%s\t%s\t%s\t%s\t%s\n", f.Fix, f.S, f.P, f.O, f.New.S, f.New.O)
	}
	if !in.Apply || len(out.Fixes) == 0 {
		return out, nil
	}
	add = slices.DeleteFunc(add, func(l store.Link) bool { return slices.Contains(del, l) }) // a repoint onto an edge being deleted
	if err := in.Store.KVLink(ctx, in.Project, add, del); err != nil {
		return out, err
	}
	fmt.Fprintf(in.Out, "applied: %d deleted, %d added\n", len(del), len(add))
	return out, nil
}
