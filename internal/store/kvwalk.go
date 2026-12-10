// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// A walk goes out from the keys a read named, level by level along kv_link, both ways, and returns every key it meets with
// its head. Depth 1 is the named keys themselves (their edges); a key at depth d is d-1 hops from one.

const (
	// KVWalkMaxDepth is the deepest walk a read takes.
	KVWalkMaxDepth = 10
	// KVWalkCap bounds the keys one walk returns, so a hub (a key with many edges) cannot flood the answer.
	KVWalkCap = 500
	// kvWalkBatch bounds the keys of one query: a level can be wide (a start of every key), and SQLite bounds the variables.
	kvWalkBatch = 400
)

// Via is the edge that first reached a key. Inverse is set when the reached key is the link's object: its own side reads
// the predicate inverted (KVInverse), so "o superseded_by s", never "o supersedes s". By is the link's by, when it has one.
type Via struct {
	S       string `json:"s"`
	P       string `json:"p"`
	O       string `json:"o"`
	Inverse string `json:"inverse,omitempty"`
	By      string `json:"by,omitempty"`
}

// Reached is a key a walk met past depth 1: its head (the value, never the body), its shortest depth and the edge that
// first reached it. A key written as a link object under global/ is named so, the way a read of it names it. Score is set
// only when a read ranks the walk by a context (search.KVRank). Object is set, on a walk that asks for objects, when the
// far end is no key (a pointer: chat:<id>, repo@sha): it has no head and is never walked on. Project is set only on the
// object of a link that named another project (o_project): the key was read there, in that project's own and global
// notes, and is shown with that project's label (projectLabel: its path under the reader's workspace, else its first
// alias, else its short key, /<subfolder> when the link named one); it is reached, not walked on.
type Reached struct {
	Key     string   `json:"key"`
	Project string   `json:"project,omitempty"`
	Head    string   `json:"head,omitempty"`
	Depth   int      `json:"depth"`
	Via     Via      `json:"via"`
	Score   *float64 `json:"score,omitempty"`
	Object  bool     `json:"object,omitempty"`
	// SupersededBy names the keys whose live supersedes link points at this one: it is old, never quote it as current.
	SupersededBy []string `json:"superseded_by,omitempty"`
}

// KVWalkIn starts a walk. Start is the depth-1 keys (they are never reached again); Depth is the deepest level, 2 or more
// walks; Cap is the most keys returned, zero meaning KVWalkCap; At, zero for now, walks the edges and notes as they stood
// then; WithDeleted also walks deleted keys; KeysOnly leaves the heads out; Objects also returns each far end that is no
// key, as an Object, counted in the cap and never walked on (a deleted key is not an object: it is left out unless
// WithDeleted; with At, a key written after At was no key then, so it is an object of that time).
type KVWalkIn struct {
	Project     string
	Start       []string
	Depth       int
	Cap         int
	At          time.Time
	WithDeleted bool
	KeysOnly    bool
	Objects     bool
	batch       int // keys per query, zero meaning kvWalkBatch; a test makes it small to see a level read in parts
}

// KVWalkOut is what the walk met, in the order it met it: by depth, then by the edges in (s, p, o) order. Truncated says
// the cap stopped it: more keys stood beyond the last one.
type KVWalkOut struct {
	Reached   []Reached
	Truncated bool
}

// KVWalk walks the links breadth first from in.Start to in.Depth. Every key appears once, at its shortest depth; a link's
// far end that is not a key (a pointer: chat:<id>, repo@sha) is returned only when in.Objects asks, as an Object, and is
// never walked on; a deleted one (unless WithDeleted) is neither returned nor walked on. The object of a link that names
// its project (o_project) is read in that project, its own and global notes, and returned with Project set: reached, not
// walked on (its own links are that project's); a key of one name in two projects is two ends.
func (s *Store) KVWalk(ctx context.Context, in KVWalkIn) (KVWalkOut, error) {
	out := KVWalkOut{Reached: []Reached{}}
	if in.Depth < 2 {
		return out, nil
	}
	if in.Cap <= 0 {
		in.Cap = KVWalkCap
	}
	if in.batch <= 0 {
		in.batch = kvWalkBatch
	}
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return out, err
	}
	seen := map[walkEnd]bool{}
	for _, k := range in.Start {
		seen[walkEnd{key: k}] = true
	}
	labels := s.labelsFor(project)
	frontier := in.Start
	for depth := 2; depth <= in.Depth && len(frontier) > 0; depth++ {
		links, err := s.levelLinks(ctx, project, frontier, in)
		if err != nil {
			return out, err
		}
		near := map[string]bool{}
		for _, k := range frontier {
			near[k] = true
		}
		// The far ends of the level's links, each with the first link (in s, p, o order) that names it.
		var cand []walkEnd
		via := map[walkEnd]Via{}
		docs := map[walkEnd]bool{} // the object of a docs link: a file path, shown as a pointer, never read as a note
		for _, l := range links {
			for _, e := range [2]struct {
				far    walkEnd
				near   string
				object bool
			}{{walkEnd{l.OProject, l.O}, l.S, true}, {walkEnd{"", l.S}, l.O, false}} {
				// a link that names its object's project does not touch this scope's key of that name
				if !near[e.near] || seen[e.far] || !e.object && l.OProject != "" {
					continue
				}
				if _, ok := via[e.far]; ok {
					continue
				}
				v := Via{S: l.S, P: l.P, O: l.O, By: l.By}
				if e.object {
					v.Inverse = KVInverse[l.P]
				}
				via[e.far] = v
				docs[e.far] = e.object && l.P == KVDocs
				cand = append(cand, e.far)
			}
		}
		// Only the far ends that are keys are returned and walked on, read part by part until the cap.
		var next []string
		for part := range slices.Chunk(cand, in.batch) {
			heads, dead, err := s.walkEndHeads(ctx, project, part, in)
			if err != nil {
				return out, err
			}
			for _, e := range part {
				seen[e] = true
				head, ok := heads[e]
				if docs[e] {
					head, ok = "", false // a path, even where a key of that name exists: never read, never walked on
				}
				if !ok && (!in.Objects || dead[e] && !docs[e]) { // a docs path is shown even where a deleted key had its name
					continue
				}
				if len(out.Reached) == in.Cap {
					out.Truncated = true
					return out, nil
				}
				r := Reached{Key: e.key, Depth: depth, Via: via[e]}
				if r.Project, err = labels.of(ctx, e.project); err != nil {
					return out, err
				}
				if !ok { // a pointer: shown where it hangs, never walked on
					r.Object = true
					out.Reached = append(out.Reached, r)
					continue
				}
				if !in.KeysOnly {
					r.Head = head
				}
				out.Reached = append(out.Reached, r)
				if e.project != "" { // another project's key: reached, not walked on
					continue
				}
				next = append(next, e.key)
				// a global note is linked from as its stored name, without the prefix
				if g, ok := strings.CutPrefix(e.key, GlobalPrefix); ok && !seen[walkEnd{key: g}] {
					seen[walkEnd{key: g}] = true
					next = append(next, g)
				}
			}
		}
		frontier = next
	}
	return out, nil
}

// walkEnd is one end a walk meets: a key and the project a link named for it (o_project), "" for the walk's own scope.
type walkEnd struct{ project, key string }

// walkEndHeads is walkHeads for ends: each group of ends is read in its project, the walk's own scope for "".
func (s *Store) walkEndHeads(ctx context.Context, project string, ends []walkEnd, in KVWalkIn) (map[walkEnd]string, map[walkEnd]bool, error) {
	heads, dead := map[walkEnd]string{}, map[walkEnd]bool{}
	byProject := map[string][]string{}
	for _, e := range ends {
		byProject[e.project] = append(byProject[e.project], e.key)
	}
	for p, names := range byProject {
		scope, _ := splitOProject(p) // a subfolder is a label: the notes are read in the whole project
		if p == "" {
			scope = project
		}
		h, d, err := s.walkHeads(ctx, scope, names, in)
		if err != nil {
			return nil, nil, err
		}
		for k, v := range h {
			heads[walkEnd{p, k}] = v
		}
		for k := range d {
			dead[walkEnd{p, k}] = true
		}
	}
	return heads, dead, nil
}

// levelLinks returns the links into or out of any frontier key, read in parts, sorted by (s, p, o) with each once, so the
// order does not depend on where a part was cut; among one subject's links a solution (solved_by, fixed_by) comes first,
// so the walk reaches a problem's fix before its other neighbours (kvPredRank).
func (s *Store) levelLinks(ctx context.Context, project string, frontier []string, in KVWalkIn) ([]Link, error) {
	var links []Link
	for part := range slices.Chunk(frontier, in.batch) {
		l, err := s.liveLinks(ctx, project, `s IN (%s) OR o IN (%s)`, part, in.At)
		if err != nil {
			return nil, err
		}
		links = append(links, l...)
	}
	cmpLink := func(a, b Link) int {
		return cmp.Or(cmp.Compare(a.S, b.S), cmp.Compare(kvPredRank(a.P), kvPredRank(b.P)), cmp.Compare(a.P, b.P), cmp.Compare(a.O, b.O), cmp.Compare(a.OProject, b.OProject))
	}
	slices.SortFunc(links, cmpLink)
	return slices.CompactFunc(links, func(a, b Link) bool { return cmpLink(a, b) == 0 }), nil
}

// walkHeads reads the heads of the names that are keys, by the name as asked: a read of global/x answers x, so the global
// names are read apart and given their prefix back. dead is the names that are deleted keys, filled only on a walk that
// asks for objects (it reads the deleted ones too, to tell a deleted key from a pointer) and not for deleted keys.
func (s *Store) walkHeads(ctx context.Context, project string, names []string, in KVWalkIn) (heads map[string]string, dead map[string]bool, err error) {
	heads, dead = map[string]string{}, map[string]bool{}
	var plain, global []string
	for _, k := range names {
		if strings.HasPrefix(k, GlobalPrefix) {
			global = append(global, k)
		} else {
			plain = append(plain, k)
		}
	}
	for _, q := range []struct {
		names  []string
		prefix string
	}{{plain, ""}, {global, GlobalPrefix}} {
		if len(q.names) == 0 {
			continue
		}
		kv, err := s.KVReadFull(ctx, project, q.names, nil, in.At, in.WithDeleted || in.Objects, false)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range kv {
			if e.DeletedAt != nil && !in.WithDeleted {
				dead[q.prefix+e.Key] = true
				continue
			}
			heads[q.prefix+e.Key] = e.Value
		}
	}
	return heads, dead, nil
}
