// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The fixes a dangling edge gets.
const (
	FixRepoint = "repoint"
	FixDelete  = "delete"
)

// The reasons a fix names: the gone end was written global/X and X is live; the gone end's family has a live member;
// nothing found.
const (
	WhyGlobal = "global"
	WhyFamily = "family"
	WhyGone   = "gone"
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
// whose X is live is repointed to X; a missing key whose family (stemOf) has a live member is repointed to the newest of
// them; anything else is deleted. A repoint that would point under NeverLinked or at the other end itself is a delete.
func Dangle(in DangleIn) []DanglingFix {
	never, suffix := NeverLinked(in.Roles), in.Roles.Pattern("stem_suffix")
	newest := map[string]string{}
	firsts := map[string]bool{}
	for k, rid := range in.Live {
		firsts[strings.SplitN(k, "/", 2)[0]] = true
		if hasPrefix(k, never) {
			continue
		}
		s := stemOf(k, suffix)
		if cur, ok := newest[s]; !ok || rid > in.Live[cur] || (rid == in.Live[cur] && k > cur) {
			newest[s] = k
		}
	}
	live := func(k string) bool { _, ok := in.Live[k]; return ok }
	// a path such as docs/x.md has the key shape too: an object is taken for a key only when its first segment is the first
	// segment of a live key (or it is global/ and the rest is)
	keyLike := func(o string) bool {
		o = strings.TrimPrefix(o, store.GlobalPrefix)
		return store.KVKeyShape.MatchString(o) && firsts[strings.SplitN(o, "/", 2)[0]]
	}
	to := func(k string) (string, string) {
		if g, ok := strings.CutPrefix(k, store.GlobalPrefix); ok && live(g) {
			return g, WhyGlobal
		}
		if n := newest[stemOf(k, suffix)]; n != "" {
			return n, WhyFamily
		}
		return "", WhyGone
	}
	var out []DanglingFix
	seen := map[store.Link]bool{}
	for _, l := range in.Edges {
		sGone := !live(l.S)
		oGone := keyLike(l.O) && !live(l.O)
		if seen[l] || !(sGone || oGone) {
			continue
		}
		seen[l] = true
		f := DanglingFix{Link: l, Fix: FixDelete, Why: WhyGone}
		s, o, why := l.S, l.O, WhyGone
		if sGone {
			s, why = to(l.S)
		}
		if oGone {
			var w string
			if o, w = to(l.O); why == WhyGone || !sGone {
				why = w
			}
		}
		if s != "" && o != "" && s != o && !hasPrefix(o, never) {
			f.Fix, f.New, f.Why = FixRepoint, store.Link{S: s, P: l.P, O: o}, why
		}
		out = append(out, f)
	}
	return out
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
	dl := DangleIn{Live: make(map[string]int64, len(heads)), Roles: in.Roles}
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
				if e.OProject != "" {
					continue // an edge into another project's key is not judged by this project's keys, nor fixed here
				}
				dl.Edges = append(dl.Edges, store.Link{S: k, P: e.P, O: e.O})
			}
			for _, e := range ei[k] {
				dl.Edges = append(dl.Edges, store.Link{S: e.S, P: e.P, O: k})
			}
		}
	}
	out.Fixes = Dangle(dl)
	for _, f := range out.Fixes {
		if f.Fix == FixRepoint {
			out.Repoint++
		} else {
			out.Deleted++
		}
	}
	fmt.Fprintf(in.Out, "dangling %d: repoint %d, delete %d\n", len(out.Fixes), out.Repoint, out.Deleted)
	for _, f := range out.Fixes {
		fmt.Fprintf(in.Out, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", f.Fix, f.S, f.P, f.O, f.New.S, f.New.O, f.Why)
	}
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
	var add, del []store.Link
	sc := bufio.NewScanner(in.Plan)
	sc.Buffer(make([]byte, 0, 4096), undoLineMax)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "dangling ") {
			continue
		}
		f := strings.Split(line, "\t")
		bad := len(f) < 6 || f[1] == "" || f[2] == "" || f[3] == ""
		switch {
		case bad:
		case f[0] == FixDelete:
			del = append(del, store.Link{S: f[1], P: f[2], O: f[3]})
			continue
		case f[0] == FixRepoint && f[4] != "" && f[5] != "":
			del = append(del, store.Link{S: f[1], P: f[2], O: f[3]})
			add = append(add, store.Link{S: f[4], P: f[2], O: f[5]})
			continue
		}
		return out, fmt.Errorf("plan line %d is not a fix (fix, s, p, o, new s, new o, tab-separated): %q", n, line)
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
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
