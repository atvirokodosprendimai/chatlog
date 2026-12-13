// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"slices"
	"strings"
)

// KvEnd is one end a walk meets: a key and the project a link named for it (o_project), "" for the walk's own scope.
type KvEnd struct{ Project, Key string }

// KvVia is the edge that first reached an end. Inverse is set when the reached end is the link's object.
type KvVia struct{ S, P, O, Inverse, By string }

// KvLinkOrderIn is the links of one level, as the reads of its parts returned them.
type KvLinkOrderIn struct{ Links []KvLink }

// KvLinkOrderOut is the links sorted by (s, p, o) with each once.
type KvLinkOrderOut struct{ Links []KvLink }

// KvLinkOrder sorts a level's links so the order does not depend on where a part was cut; among one subject's links a
// solution (solved_by, fixed_by) comes first, so the walk reaches a problem's fix before its other neighbours.
func KvLinkOrder(in KvLinkOrderIn) KvLinkOrderOut {
	links := slices.Clone(in.Links)
	cmpLink := func(a, b KvLink) int {
		return cmp.Or(cmp.Compare(a.S, b.S), cmp.Compare(predRank(a.P), predRank(b.P)), cmp.Compare(a.P, b.P), cmp.Compare(a.O, b.O), cmp.Compare(a.OProject, b.OProject))
	}
	slices.SortFunc(links, cmpLink)
	return KvLinkOrderOut{Links: slices.CompactFunc(links, func(a, b KvLink) bool { return cmpLink(a, b) == 0 })}
}

// KvWalkLevelIn is the sorted links of one level, the keys of its frontier, the ends already met and the predicate
// inverses (an object's own side reads the predicate inverted).
type KvWalkLevelIn struct {
	Links    []KvLink
	Frontier []string
	Seen     map[KvEnd]bool
	Inverse  map[string]string
}

// KvWalkLevelOut is the far ends of the level, each with the first link that names it (Via) and, for the object of a docs
// link, Docs: a file path, shown as a pointer, never read as a note.
type KvWalkLevelOut struct {
	Cand []KvEnd
	Via  map[KvEnd]KvVia
	Docs map[KvEnd]bool
}

// KvWalkLevel finds the far ends of the level's links: a link whose object names its own project does not touch this
// scope's key of that name, and an end met before is not met again.
func KvWalkLevel(in KvWalkLevelIn) KvWalkLevelOut {
	near := map[string]bool{}
	for _, k := range in.Frontier {
		near[k] = true
	}
	out := KvWalkLevelOut{Via: map[KvEnd]KvVia{}, Docs: map[KvEnd]bool{}}
	for _, l := range in.Links {
		for _, e := range [2]struct {
			far    KvEnd
			near   string
			object bool
		}{{KvEnd{l.OProject, l.O}, l.S, true}, {KvEnd{"", l.S}, l.O, false}} {
			if !near[e.near] || in.Seen[e.far] || !e.object && l.OProject != "" {
				continue
			}
			if _, ok := out.Via[e.far]; ok {
				continue
			}
			v := KvVia{S: l.S, P: l.P, O: l.O, By: l.By}
			if e.object {
				v.Inverse = in.Inverse[l.P]
			}
			out.Via[e.far] = v
			out.Docs[e.far] = e.object && l.P == KvDocs
			out.Cand = append(out.Cand, e.far)
		}
	}
	return out
}

// KvWalkPartIn is one part of a level's far ends with what the notes said of them: the head of each end that is a key,
// the ends that are deleted keys (filled only on a walk that asks for objects), the ends that are docs paths, the ends met
// before, the walk's options and the number of ends it holds so far.
type KvWalkPartIn struct {
	Part              []KvEnd
	Heads             map[KvEnd]string
	Dead, Docs, Seen  map[KvEnd]bool
	Objects, KeysOnly bool
	Cap, Have         int
}

// KvWalkItem is an end the walk returns: a key with its head, or an Object, a pointer with none.
type KvWalkItem struct {
	End    KvEnd
	Object bool
	Head   string
}

// KvWalkPartOut is what the part returns in order, the keys to walk on (Next), every end now met (Mark) and whether the cap
// stopped the walk inside this part.
type KvWalkPartOut struct {
	Items     []KvWalkItem
	Next      []string
	Mark      []KvEnd
	Truncated bool
}

// KvWalkPart decides, end by end, what a walk returns: a key with its head, a pointer only when objects are asked (a
// docs path even where a deleted key had its name), nothing for a deleted key; another project's key is reached and not
// walked on; a global note is walked on as its stored name too.
func KvWalkPart(in KvWalkPartIn) KvWalkPartOut {
	var out KvWalkPartOut
	marked := map[KvEnd]bool{}
	have := in.Have
	for _, e := range in.Part {
		marked[e] = true
		out.Mark = append(out.Mark, e)
		head, ok := in.Heads[e]
		if in.Docs[e] {
			head, ok = "", false // a path, even where a key of that name exists: never read, never walked on
		}
		if !ok && (!in.Objects || in.Dead[e] && !in.Docs[e]) {
			continue
		}
		if have == in.Cap {
			out.Truncated = true
			return out
		}
		have++
		if !ok { // a pointer: shown where it hangs, never walked on
			out.Items = append(out.Items, KvWalkItem{End: e, Object: true})
			continue
		}
		item := KvWalkItem{End: e}
		if !in.KeysOnly {
			item.Head = head
		}
		out.Items = append(out.Items, item)
		if e.Project != "" { // another project's key: reached, not walked on
			continue
		}
		out.Next = append(out.Next, e.Key)
		// a global note is linked from as its stored name, without the prefix
		if g, ok := strings.CutPrefix(e.Key, KvGlobalPrefix); ok {
			ge := KvEnd{Key: g}
			if !in.Seen[ge] && !marked[ge] {
				marked[ge] = true
				out.Mark = append(out.Mark, ge)
				out.Next = append(out.Next, g)
			}
		}
	}
	return out
}

// KvHeadRow is a note a walk read for an end: its stored key, head and whether it is a delete.
type KvHeadRow struct {
	Key, Value string
	Deleted    bool
}

// KvHeadsIn is the rows read for the names of one group (Prefix is "global/" for the global names, whose rows come back
// without it) and whether the walk also walks deleted keys.
type KvHeadsIn struct {
	Prefix      string
	Rows        []KvHeadRow
	WithDeleted bool
}

// KvHeadsOut is the head of each name that is a key and the names that are deleted keys, both by the name as asked.
type KvHeadsOut struct {
	Heads map[string]string
	Dead  map[string]bool
}

// KvHeads sorts the rows of a walk's read into heads and deleted keys.
func KvHeads(in KvHeadsIn) KvHeadsOut {
	out := KvHeadsOut{Heads: map[string]string{}, Dead: map[string]bool{}}
	for _, e := range in.Rows {
		if e.Deleted && !in.WithDeleted {
			out.Dead[in.Prefix+e.Key] = true
			continue
		}
		out.Heads[in.Prefix+e.Key] = e.Value
	}
	return out
}
