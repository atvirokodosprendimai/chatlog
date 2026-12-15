// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

const (
	// KvSupersedes is the predicate that makes its object old: a walk marks that key superseded_by its subject.
	KvSupersedes = "supersedes"
	// KvDocs is the predicate whose object is a file path: a walk shows it and never reads it as a note.
	KvDocs = "docs"
	// KvSolvedBy is the predicate from a problem to its solution; fixed_by, older, means the same.
	KvSolvedBy = "solved_by"
	// KvObjectMax is the longest link object in bytes: a longer one refuses the whole write.
	KvObjectMax = 256
	// KvOProjectMax is the longest o_project a link takes, in bytes.
	KvOProjectMax = 256
	// KvLoopDepth is how many supersedes edges a cycle check follows from a new link's object before it gives up, so it
	// sees a cycle of at most KvLoopDepth+1 edges counting the new one; a longer chain that comes back is not seen.
	KvLoopDepth = 64
)

// KvLink is one edge: s is a key, o a key or a pointer, By who stated it, OProject the project the object lives in.
type KvLink struct{ S, P, O, By, OProject string }

// KvRelationIn is a predicate.
type KvRelationIn struct{ P string }

// KvRelationOut is the relation the predicate names.
type KvRelationOut struct{ Relation string }

// KvRelation is the relation a predicate names: fixed_by is solved_by, every other predicate is itself.
func KvRelation(in KvRelationIn) KvRelationOut { return KvRelationOut{Relation: relation(in.P)} }

func relation(p string) string {
	if p == "fixed_by" {
		return KvSolvedBy
	}
	return p
}

// KvPredRankIn is a predicate.
type KvPredRankIn struct{ P string }

// KvPredRankOut orders the edges out of one key: 0 first.
type KvPredRankOut struct{ Rank int }

// KvPredRank puts a problem's solution (solved_by, fixed_by) first, so a recall that meets the problem reaches its fix
// first; the rest keep their order.
func KvPredRank(in KvPredRankIn) KvPredRankOut { return KvPredRankOut{Rank: predRank(in.P)} }

func predRank(p string) int {
	if relation(p) == KvSolvedBy {
		return 0
	}
	return 1
}

// KvLinkShapeIn is a link as stored (its subject without global/) and the closed lists its predicate and by come from.
type KvLinkShapeIn struct {
	Link       KvLink
	Predicates []string
	Bys        []string
}

// KvLinkShapeOut is the reason the link is refused, "" when its shape is right.
type KvLinkShapeOut struct{ Reason string }

// KvLinkShape checks one link: its predicate is on the list, its object is 1 to KvObjectMax bytes with no spaces, its by
// is on the list or empty, its subject is a key.
func KvLinkShape(in KvLinkShapeIn) KvLinkShapeOut {
	l := in.Link
	switch {
	case !slices.Contains(in.Predicates, l.P):
		return KvLinkShapeOut{fmt.Sprintf("link %s %s %s: predicate not one of %s", l.S, l.P, l.O, strings.Join(in.Predicates, ", "))}
	case l.O == "" || len(l.O) > KvObjectMax:
		return KvLinkShapeOut{fmt.Sprintf("link %s %s %q: an object of 1 to %d bytes", l.S, l.P, l.O, KvObjectMax)}
	case strings.ContainsAny(l.O, " \t\r\n"):
		return KvLinkShapeOut{fmt.Sprintf("link %s %s %q: no spaces in the object", l.S, l.P, l.O)}
	case l.By != "" && !slices.Contains(in.Bys, l.By):
		return KvLinkShapeOut{fmt.Sprintf("link %s %s %s: by %q is not one of %s (or left out); the owner's value is the role system/owner_by (docs/system.md)", l.S, l.P, l.O, l.By, strings.Join(in.Bys, ", "))}
	}
	return KvLinkShapeOut{Reason: keyReason(l.S)}
}

// KvObjectShapeIn is a link's object and the o_project a caller named for it.
type KvObjectShapeIn struct{ O, OProject string }

// KvObjectShapeOut is the reason the o_project is refused before any project is looked up, "" when it may be.
type KvObjectShapeOut struct{ Reason string }

// KvObjectShape checks an o_project that is set: not over KvOProjectMax, no control character, the object not under
// global/ (it names its scope already) and a key in shape (a pointer lives in no project).
func KvObjectShape(in KvObjectShapeIn) KvObjectShapeOut {
	o, oproject := in.O, in.OProject
	switch {
	case len(oproject) > KvOProjectMax:
		return KvObjectShapeOut{fmt.Sprintf("object %s: o_project of %d bytes: at most %d", o, len(oproject), KvOProjectMax)}
	case strings.ContainsFunc(oproject, unicode.IsControl):
		return KvObjectShapeOut{fmt.Sprintf("object %s: o_project %q holds a control character", o, oproject)}
	case strings.HasPrefix(o, KvGlobalPrefix):
		return KvObjectShapeOut{fmt.Sprintf("object %s: o_project %q: an object under %s is in the global notes already; leave o_project out", o, oproject, KvGlobalPrefix)}
	case !KvKeyShape.MatchString(o):
		return KvObjectShapeOut{fmt.Sprintf("object %s: o_project %q: the object is no key (prefix/name), and a pointer lives in no project; leave o_project out", o, oproject)}
	}
	return KvObjectShapeOut{}
}

// KvObjectKeyIn is what the shell found when it resolved an o_project that named a project without error: the project's
// key and subfolder, whether the store knows it, whether that key is a repository root commit (a sha), the scope Col the
// link's subject is in, and, for the refusal text, the workspace and the paths known under it.
type KvObjectKeyIn struct {
	O, OProject string
	Col         string
	Key, Sub    string
	Found       bool
	KeyIsSha    bool
	Workspace   string
	KnownPaths  string
}

// KvObjectKeyOut is the reason it is refused, or Same: the project is the subject's own, so the edge is the same as one
// without o_project and the stored o_project is "". With neither, the stored o_project is the key, /<subfolder> after it.
type KvObjectKeyOut struct {
	Reason string
	Same   bool
}

// KvObjectKey judges a resolved o_project: "*" and global name no one project, the subject's own project is no
// o_project, a subfolder is kept only in a repository's project, and a name the store does not know is refused.
func KvObjectKey(in KvObjectKeyIn) KvObjectKeyOut {
	o, oproject := in.O, in.OProject
	switch {
	case in.Key == KvAllProjects:
		return KvObjectKeyOut{Reason: fmt.Sprintf(`object %s: o_project "*": a link names one project`, o)}
	case in.Key == KvGlobalProject:
		return KvObjectKeyOut{Reason: fmt.Sprintf("object %s: o_project global: write the object as %s%s instead", o, KvGlobalPrefix, o)}
	case in.Key == in.Col:
		return KvObjectKeyOut{Same: true}
	case in.Sub != "" && !in.KeyIsSha:
		return KvObjectKeyOut{Reason: fmt.Sprintf("object %s: o_project %q: a subfolder is kept only in a repository's project (its key a root commit)", o, oproject)}
	case !in.Found: // an add or a read; a delete went to the live edge by label
		msg := fmt.Sprintf("object %s: o_project %q names no project this store knows; list them with `chatlog project ls`", o, oproject)
		if in.Workspace != "" {
			msg += "; the paths under the workspace " + in.Workspace + ": " + in.KnownPaths
		}
		return KvObjectKeyOut{Reason: msg}
	}
	return KvObjectKeyOut{}
}

// KvStoredLabel is a stored o_project of a live edge and the label a reader is told for it.
type KvStoredLabel struct{ Stored, Label string }

// KvLiveByLabelIn is a delete whose o_project names no project now (Link: the link as stored) and the o_project of each
// live edge (s, p, o) naming a project, in the order they were first written, each with its label.
type KvLiveByLabelIn struct {
	Link KvLink
	Live []KvStoredLabel
}

// KvLiveByLabelOut is the stored o_project the delete cancels, or the Reason it is refused.
type KvLiveByLabelOut struct {
	Pick   string
	Reason string
}

// KvLiveByLabel picks, for a delete, the live edge whose label (or stored value) reads as the name the caller gave. With
// no live edge naming a project the name is kept as written (its tombstone cancels nothing); with live ones none or
// several of which read so, it is refused, naming them.
func KvLiveByLabel(in KvLiveByLabelIn) KvLiveByLabelOut {
	l := in.Link
	name := strings.TrimSpace(l.OProject)
	var shown, match []string
	for _, v := range in.Live {
		shown = append(shown, v.Label)
		if v.Label == name || v.Stored == name {
			match = append(match, v.Stored)
		}
	}
	switch {
	case len(match) == 1:
		return KvLiveByLabelOut{Pick: match[0]}
	case len(shown) == 0:
		return KvLiveByLabelOut{Pick: name}
	}
	return KvLiveByLabelOut{Reason: fmt.Sprintf("link %s %s %s: o_project %q names no project now, and its live edges read as %s: name one of them", l.S, l.P, l.O, name, strings.Join(shown, ", "))}
}

// KvClashIn is the added links and the deleted links of one call, each with its o_project resolved, and the deletes as the
// caller wrote them (Written: the o_project the caller named, "" when none).
type KvClashIn struct {
	Add, Del []KvLink
	Written  []KvLink
}

// KvClashOut is the reason a link is both added and deleted, "" when none is.
type KvClashOut struct{ Reason string }

// KvClash refuses a link that one call both adds and deletes.
func KvClash(in KvClashIn) KvClashOut {
	for j, l := range in.Del {
		if slices.ContainsFunc(in.Add, func(a KvLink) bool { return a.S == l.S && a.P == l.P && a.O == l.O && a.OProject == l.OProject }) {
			if in.Written[j].OProject != "" {
				return KvClashOut{fmt.Sprintf("link %s %s %s (o_project %s): both added and deleted", l.S, l.P, l.O, in.Written[j].OProject)}
			}
			return KvClashOut{fmt.Sprintf("link %s %s %s: both added and deleted", l.S, l.P, l.O)}
		}
	}
	return KvClashOut{}
}

// KvQualifyIn is a link and whether it lives in the global notes.
type KvQualifyIn struct {
	Global bool
	Link   KvLink
}

// KvQualifyOut is the link with its keys qualified.
type KvQualifyOut struct{ Link KvLink }

// KvQualify gives the keys of a global link the global/ prefix (once), so global/x and x are one key in the global notes
// and two keys elsewhere.
func KvQualify(in KvQualifyIn) KvQualifyOut {
	l := in.Link
	if in.Global {
		l.S, l.O = KvGlobalPrefix+strings.TrimPrefix(l.S, KvGlobalPrefix), KvGlobalPrefix+strings.TrimPrefix(l.O, KvGlobalPrefix)
	}
	return KvQualifyOut{Link: l}
}

// KvLoopsIn is one call's added links and the live supersedes edges they meet, keys as the store qualifies them; Depth
// bounds the walk (0: KvLoopDepth).
type KvLoopsIn struct {
	Add, Live []KvLink
	Depth     int
}

// KvLoop is a refused added link, its place in KvLoopsIn.Add, and the path that makes it a loop, the link's subject first
// and last (A > B > A); a self edge is the path A > A.
type KvLoop struct {
	Link  KvLink
	Index int
	Path  []string
}

// KvLoopsOut is every added link that is a loop, in the order added; none means every link may be written.
type KvLoopsOut struct{ Refused []KvLoop }

// KvLoops says which added links point from a key back to itself: a link of any predicate whose object is its own
// subject (no o_project), and a supersedes link whose object already leads back to its subject through supersedes
// edges, live ones and the call's earlier adds, within Depth hops. An edge into another project's key is another key and
// never part of a loop.
func KvLoops(in KvLoopsIn) KvLoopsOut {
	depth := in.Depth
	if depth <= 0 {
		depth = KvLoopDepth
	}
	next := map[string][]string{}
	edge := func(l KvLink) {
		if l.P == KvSupersedes && l.OProject == "" && l.S != l.O {
			next[l.S] = append(next[l.S], l.O)
		}
	}
	for _, l := range in.Live {
		edge(l)
	}
	var out KvLoopsOut
	for i, l := range in.Add {
		switch {
		case l.OProject != "":
		case l.S == l.O:
			out.Refused = append(out.Refused, KvLoop{Link: l, Index: i, Path: []string{l.S, l.S}})
		case l.P == KvSupersedes:
			if back := pathTo(next, l.O, l.S, depth); back != nil {
				out.Refused = append(out.Refused, KvLoop{Link: l, Index: i, Path: append([]string{l.S}, back...)})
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
					slices.Reverse(path)
					return path
				}
				more = append(more, n)
			}
		}
		frontier = more
	}
	return nil
}

// KvLoopReasonIn is the first loop found and the link as the caller wrote it.
type KvLoopReasonIn struct {
	Written KvLink
	Loop    KvLoop
}

// KvLoopReasonOut is the refusal text naming the link and the path.
type KvLoopReasonOut struct{ Reason string }

// KvLoopReason words the refusal of a loop: a self edge, or the cycle with its path.
func KvLoopReason(in KvLoopReasonIn) KvLoopReasonOut {
	w, loop := in.Written, in.Loop
	if loop.Link.S == loop.Link.O {
		return KvLoopReasonOut{fmt.Sprintf("link %s %s %s: a key never links to itself (its history keeps the old value)", w.S, w.P, w.O)}
	}
	return KvLoopReasonOut{fmt.Sprintf("link %s %s %s: closes the cycle %s; a key never replaces itself (supersedes chains are checked %d edges deep); delete the edge that leads back first", w.S, w.P, w.O, strings.Join(loop.Path, " > "), KvLoopDepth)}
}

// KvLinkDelProbe is one requested delete with what the store saw before the call: Here, a live edge (s, p, o) in the scope
// the call resolves; Global, one in the global notes, read only when that scope is a project's.
type KvLinkDelProbe struct {
	Link         KvLink
	Here, Global bool
}

// KvLinkDelIn is the deletes of one call, in the order asked.
type KvLinkDelIn struct{ Probes []KvLinkDelProbe }

// KvLinkMiss is a requested delete that ended no edge. HeldIn is "global" when the same edge is live in the global notes
// while the call was in a project's scope, else empty.
type KvLinkMiss struct {
	Link   KvLink
	HeldIn string
}

// KvLinkDelOut says which probes to write a tombstone for (Ended, by index into Probes) and which found nothing to end.
// A repeat of an edge asked earlier in the same call is dropped: it ends nothing a second time.
type KvLinkDelOut struct {
	Ended    []int
	NotFound []KvLinkMiss
}

// KvLinkDel is the one decision of a delete: live here, ended; else not found, naming the global notes when they hold it.
func KvLinkDel(in KvLinkDelIn) KvLinkDelOut {
	var out KvLinkDelOut
	seen := map[KvLink]bool{}
	for i, p := range in.Probes {
		key := p.Link
		key.By = ""
		if seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case p.Here:
			out.Ended = append(out.Ended, i)
		case p.Global:
			out.NotFound = append(out.NotFound, KvLinkMiss{Link: p.Link, HeldIn: "global"})
		default:
			out.NotFound = append(out.NotFound, KvLinkMiss{Link: p.Link})
		}
	}
	return out
}
