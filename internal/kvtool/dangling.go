// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The fixes a dangling edge gets.
const (
	FixRepoint = domain.FixRepoint
	FixDelete  = domain.FixDelete
)

// The reasons a fix names: the gone end was written global/X and X is live; the gone end's family has a live member;
// nothing found.
const (
	WhyGlobal = domain.WhyGlobal
	WhyFamily = domain.WhyFamily
	WhyGone   = domain.WhyGone
)

// DanglingFix is one edge with an end that is no live key, and what to do with it: repoint (New is the edge with that end
// on a live key), or delete; Why says how the fix was found.
type DanglingFix struct {
	store.Link
	Fix string
	New store.Link
	Why string
}

// DangleIn is the live keys, each with the rid of its last row (a larger rid is a newer write), and the edges to judge.
type DangleIn struct {
	Live  map[string]int64
	Edges []store.Link
	Roles system.Roles // the never-linked prefixes and the stem suffix; zero = defaults
}

// Dangle returns, in the order of the edges and once each, the edges whose subject is no live key or whose object reads
// as a key (store.KVKeyShape, under a live key's first segment) and is no live key, each with its fix: a missing global/X
// whose X is live is repointed to X; a missing key whose family has a live member is repointed to the newest of
// them; anything else is deleted. A repoint that would point under NeverLinked or at the other end itself is a delete.
func Dangle(in DangleIn) []DanglingFix {
	d := dangleRoles(in.Roles)
	d.Live, d.Edges = in.Live, linksIn(in.Edges)
	return fixesOut(domain.Dangle(d).Fixes)
}

// DanglingIn is one look at the edges of Project; the fixes are printed, never written (ApplyDangling writes a plan).
type DanglingIn struct {
	Store   Notes
	Project string
	Out     io.Writer
	Roles   system.Roles // as in DangleIn
}

// DanglingOut is the fixes found.
type DanglingOut struct {
	Fixes            []DanglingFix
	Repoint, Deleted int
}

// Dangling reads the live keys (one KVHeads) and their edges out and in (KVEdges per edgesChunk keys) and prints each
// dangling edge with its fix as a plan: a head line, then fix, s, p, o, new s, new o, why, tab-separated. An edge with no
// live end at all is not read (no walk from a live key reaches it). The plan, filtered by hand, is what ApplyDangling takes.
func Dangling(ctx context.Context, in DanglingIn) (DanglingOut, error) {
	var out DanglingOut
	heads, err := in.Store.KVHeads(ctx, in.Project, "")
	if err != nil {
		return out, err
	}
	d := dangleRoles(in.Roles)
	d.Live = make(map[string]int64, len(heads))
	for _, h := range heads {
		d.Live[h.Key] = h.Rid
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
		d.Edges = append(d.Edges, domain.ChunkEdges(chunkIn(keys, eo, ei)).Edges...)
	}
	fixes := domain.Dangle(d).Fixes
	plan := domain.Plan(domain.PlanIn{Fixes: fixes})
	out.Fixes, out.Repoint, out.Deleted = fixesOut(fixes), plan.Repoint, plan.Deleted
	fmt.Fprint(in.Out, plan.Text)
	return out, nil
}

// ApplyDanglingIn is a plan Dangling printed (its lines filtered or cut by hand) to write into Project.
type ApplyDanglingIn struct {
	Store   Notes
	Project string
	Plan    io.Reader
	Out     io.Writer
}

// ApplyDanglingOut is how many edges the plan deleted and added.
type ApplyDanglingOut struct {
	Deleted, Added int
}

// ApplyDangling writes a plan in one KVLink call: each line deletes its edge (s, p, o), a repoint line also adds (new s,
// p, new o). The head line and blank lines are skipped; any other line that is not such a fix refuses the whole plan,
// naming its line, and nothing is written.
func ApplyDangling(ctx context.Context, in ApplyDanglingIn) (ApplyDanglingOut, error) {
	var out ApplyDanglingOut
	plan, err := domain.ParsePlan(domain.ParsePlanIn{Plan: in.Plan, LineMax: undoLineMax})
	if err != nil {
		return out, err
	}
	add, del := linksOut(plan.Add), linksOut(plan.Del)
	if len(del) == 0 {
		fmt.Fprintln(in.Out, "nothing to apply")
		return out, nil
	}
	if err := in.Store.KVLink(ctx, in.Project, add, del); err != nil {
		return out, err
	}
	out.Deleted, out.Added = len(del), len(add)
	fmt.Fprintf(in.Out, "applied: %d deleted, %d added\n", len(del), len(add))
	return out, nil
}
