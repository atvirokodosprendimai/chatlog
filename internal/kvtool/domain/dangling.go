// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strings"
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
	Link
	Fix string
	New Link
	Why string
}

// DangleIn is the live keys, each with the rid of its last row (a larger rid is a newer write), and the edges to judge;
// Never, Suffix, GlobalPrefix and KeyShape are what the roles and the store say (the never-linked prefixes, the stem
// suffix pattern, the global prefix and the shape of a key).
type DangleIn struct {
	Live         map[string]int64
	Edges        []Link
	Never        []string
	Suffix       *regexp.Regexp
	GlobalPrefix string
	KeyShape     *regexp.Regexp
}

// DangleOut is the fixes, in the order of the edges.
type DangleOut struct{ Fixes []DanglingFix }

// Dangle returns, in the order of the edges and once each, the edges whose subject is no live key or whose object reads
// as a key (KeyShape, under a live key's first segment) and is no live key, each with its fix: a missing global/X
// whose X is live is repointed to X; a missing key whose family (stemOf) has a live member is repointed to the newest of
// them; anything else is deleted. A repoint that would point under Never or at the other end itself is a delete.
func Dangle(in DangleIn) DangleOut {
	never, suffix := in.Never, in.Suffix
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
		o = strings.TrimPrefix(o, in.GlobalPrefix)
		return in.KeyShape != nil && in.KeyShape.MatchString(o) && firsts[strings.SplitN(o, "/", 2)[0]]
	}
	to := func(k string) (string, string) {
		if g, ok := strings.CutPrefix(k, in.GlobalPrefix); ok && live(g) {
			return g, WhyGlobal
		}
		if n := newest[stemOf(k, suffix)]; n != "" {
			return n, WhyFamily
		}
		return "", WhyGone
	}
	var out []DanglingFix
	seen := map[Link]bool{}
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
			f.Fix, f.New, f.Why = FixRepoint, Link{S: s, P: l.P, O: o}, why
		}
		out = append(out, f)
	}
	return DangleOut{Fixes: out}
}

// ChunkEdgesOut is the edges one chunk of keys makes, as Dangle judges them.
type ChunkEdgesOut struct{ Edges []Link }

// ChunkEdges shapes one chunk of edges read for Keys: each key's out-edges then its in-edges, as (s, p, o). An edge into
// another project's key is left out: this project's keys do not judge it, and it is not fixed here.
func ChunkEdges(in EdgesIn) ChunkEdgesOut {
	var out []Link
	for _, k := range in.Keys {
		for _, e := range in.Out[k] {
			if e.OProject != "" {
				continue
			}
			out = append(out, Link{S: k, P: e.P, O: e.O})
		}
		for _, e := range in.In[k] {
			out = append(out, Link{S: e.S, P: e.P, O: k})
		}
	}
	return ChunkEdgesOut{Edges: out}
}

// PlanIn is the fixes to print.
type PlanIn struct{ Fixes []DanglingFix }

// PlanOut is the plan text and how many fixes repoint and how many delete.
type PlanOut struct {
	Text             string
	Repoint, Deleted int
}

// Plan prints the fixes as a plan: a head line "dangling N: repoint R, delete D", then one line per fix, tab-separated:
// fix, s, p, o, new s, new o, why.
func Plan(in PlanIn) PlanOut {
	var out PlanOut
	for _, f := range in.Fixes {
		if f.Fix == FixRepoint {
			out.Repoint++
		} else {
			out.Deleted++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "dangling %d: repoint %d, delete %d\n", len(in.Fixes), out.Repoint, out.Deleted)
	for _, f := range in.Fixes {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", f.Fix, f.S, f.P, f.O, f.New.S, f.New.O, f.Why)
	}
	out.Text = b.String()
	return out
}

// ParsePlanIn is a plan Plan printed (its lines filtered or cut by hand) and the longest line it may hold.
type ParsePlanIn struct {
	Plan    io.Reader
	LineMax int
}

// ParsePlanOut is the edges to delete and to add.
type ParsePlanOut struct{ Add, Del []Link }

// ParsePlan reads a plan: each line deletes its edge (s, p, o), a repoint line also adds (new s, p, new o). The head line
// and blank lines are skipped; any other line that is not such a fix refuses the whole plan, naming its line.
func ParsePlan(in ParsePlanIn) (ParsePlanOut, error) {
	var out ParsePlanOut
	sc := bufio.NewScanner(in.Plan)
	sc.Buffer(make([]byte, 0, 4096), in.LineMax)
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
			out.Del = append(out.Del, Link{S: f[1], P: f[2], O: f[3]})
			continue
		case f[0] == FixRepoint && f[4] != "" && f[5] != "":
			out.Del = append(out.Del, Link{S: f[1], P: f[2], O: f[3]})
			out.Add = append(out.Add, Link{S: f[4], P: f[2], O: f[5]})
			continue
		}
		return ParsePlanOut{}, fmt.Errorf("plan line %d is not a fix (fix, s, p, o, new s, new o, tab-separated): %q", n, line)
	}
	return out, sc.Err()
}
