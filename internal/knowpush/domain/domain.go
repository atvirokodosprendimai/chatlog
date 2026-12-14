// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/knowpush: over plain values (the shelf prefixes the roles hold, a note's key,
// head and what its edges say) it decides which written notes are new global knowledge to push, the scopes each belongs
// to, the line a session is shown, which notes a link call may have made knowledge, and which notes a write reads.
// It reads no store, role set or clock; internal/knowpush/translate.go maps them into the In values here.
package domain

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Prefix is the prefix of a knowledge line in the events file.
const Prefix = "knowledge"

// KindSolution is the kind of a note a solved_by edge points at; any other knowledge line's kind is its shelf.
const KindSolution = "solution"

// CounterSegment is the last key segment of a counter note.
const CounterSegment = "sightings"

// LineMax bounds a line's item in bytes, as a queue push bounds its item.
const LineMax = 300

// Setup is what the roles say, as plain values: the knowledge shelves, the shelves that are knowledge only once solved,
// the tools shelf prefix ("" when none) and the scope prefix ("" when none).
type Setup struct {
	Knowledge, Solved []string
	Tools, Scope      string
}

// Facts is what a note's edges say: Solves, an edge out of it is a solved_by; Solution, an edge into it is a solved_by;
// ScopeNodes, the scope nodes its scope_edge links lead to (sorted, each once).
type Facts struct {
	Solves, Solution bool
	ScopeNodes       []string
}

// Note is one written note: its key as stored (no global/), whether it is a global note, its head and its facts.
type Note struct {
	Key    string
	Global bool
	Head   string
	Facts
}

// ClassifyIn is the setup and one written note.
type ClassifyIn struct {
	Setup Setup
	Note  Note
}

// ClassifyOut is whether the note is knowledge to push, its kind, and the scopes it belongs to (none: every session);
// Skip says why not when Send is false.
type ClassifyOut struct {
	Send   bool
	Kind   string
	Scopes []string
	Skip   string
}

// Classify says whether a written note is new global knowledge under the setup: a global note under a knowledge shelf
// (when that shelf is a solved one, only with a solution), or a solution; never a counter, a project's note or a tool note.
func Classify(in ClassifyIn) ClassifyOut {
	n, s := in.Note, in.Setup
	if counter(n.Key) {
		return ClassifyOut{Skip: "a counter"}
	}
	if !n.Global {
		return ClassifyOut{Skip: "a project's note"}
	}
	if s.Tools != "" && strings.HasPrefix(n.Key, s.Tools) {
		return ClassifyOut{Skip: "a tool note: it reaches a session when it calls the tool, never on the channel"}
	}
	kind := ""
	if shelf := shelfOf(s.Knowledge, n.Key); shelf != "" && (!hasPrefix(s.Solved, n.Key) || n.Solves) {
		kind = strings.TrimSuffix(shelf, "/")
	}
	if kind == "" && n.Solution {
		kind = KindSolution
	}
	if kind == "" {
		return ClassifyOut{Skip: "not under a knowledge prefix (with a solution where one is needed), nor a solution"}
	}
	return ClassifyOut{Send: true, Kind: kind, Scopes: ScopeNames(ScopeNamesIn{Scope: s.Scope, Nodes: n.ScopeNodes}).Names}
}

// shelfOf is the longest of the prefixes key starts with, "" when none.
func shelfOf(prefixes []string, key string) string {
	shelf := ""
	for _, p := range prefixes {
		if strings.HasPrefix(key, p) && len(p) > len(shelf) {
			shelf = p
		}
	}
	return shelf
}

// hasPrefix says key is under any of the prefixes.
func hasPrefix(prefixes []string, key string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// CounterIn is a key.
type CounterIn struct{ Key string }

// CounterOut says the key names a counter note.
type CounterOut struct{ Counter bool }

// Counter says the key names a counter note: its last segment is CounterSegment and what it counts is itself a key
// with a shelf (memo/x/sightings). A one-segment shelf's note of that name (kit/sightings) and memo/x-sightings are not.
func Counter(in CounterIn) CounterOut { return CounterOut{Counter: counter(in.Key)} }

func counter(key string) bool {
	i := strings.LastIndexByte(key, '/')
	return i >= 0 && key[i+1:] == CounterSegment && strings.Contains(key[:i], "/")
}

// ScopeNamesIn is the scope prefix and the scope nodes a note links to.
type ScopeNamesIn struct {
	Scope string
	Nodes []string
}

// ScopeNamesOut is the scope names, none when there are no nodes.
type ScopeNamesOut struct{ Names []string }

// ScopeNames are the scope nodes with the scope prefix cut off.
func ScopeNames(in ScopeNamesIn) ScopeNamesOut {
	if len(in.Nodes) == 0 {
		return ScopeNamesOut{}
	}
	names := make([]string, len(in.Nodes))
	for i, node := range in.Nodes {
		names[i] = strings.TrimPrefix(node, in.Scope)
	}
	return ScopeNamesOut{Names: names}
}

// LineIn is a key and its head.
type LineIn struct{ Key, Head string }

// LineOut is the one line a session is shown.
type LineOut struct{ Line string }

// Line is the one line a session is shown: "knowledge: <key> - <head>", the head's first line, cut on a character.
func Line(in LineIn) LineOut {
	head, _, _ := strings.Cut(in.Head, "\n")
	s := "knowledge: " + in.Key + " - " + strings.TrimSpace(head)
	if len(s) <= LineMax {
		return LineOut{Line: s}
	}
	cut := LineMax - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return LineOut{Line: s[:cut] + "…"}
}

// Link is one link a kv_link added that was not live before: whether it landed in the global notes, whether its
// predicate is a solved_by (or its older name), its subject (as stored, no global/), its object (as written) and the
// project the object lives in (empty: this scope).
type Link struct {
	Global, Solved bool
	S, O, OProject string
}

// LinkCandidatesIn is the shelves that are knowledge only once solved, the links, and the global prefix.
type LinkCandidatesIn struct {
	Solved       []string
	Links        []Link
	GlobalPrefix string
}

// LinkCandidatesOut is the keys a link call may have made knowledge.
type LinkCandidatesOut struct{ Keys []string }

// LinkCandidates are the notes a link call may have made knowledge: for each new global solved_by, its subject when
// that sits under a solved shelf (any other knowledge note was knowledge already, when written) and its object (the
// solution) unless the object lives in another project.
func LinkCandidates(in LinkCandidatesIn) LinkCandidatesOut {
	var keys []string
	for _, l := range in.Links {
		if !l.Global || !l.Solved {
			continue
		}
		if hasPrefix(in.Solved, l.S) {
			keys = append(keys, l.S)
		}
		if l.OProject == "" {
			keys = append(keys, strings.TrimPrefix(l.O, in.GlobalPrefix))
		}
	}
	return LinkCandidatesOut{Keys: keys}
}

// CandidatesIn is the keys a write changed and the global prefix.
type CandidatesIn struct {
	Keys         []string
	GlobalPrefix string
}

// CandidatesOut is the keys sorted and each once, the names to read their edges under (an edge's object is stored as
// written: a global note may be named with or without the global prefix) and the global spelling to read their heads.
type CandidatesOut struct{ Keys, Names, Global []string }

// Candidates sorts the keys, drops repeats and spells them for the reads.
func Candidates(in CandidatesIn) CandidatesOut {
	keys := slices.Compact(slices.Sorted(slices.Values(in.Keys)))
	if len(keys) == 0 {
		return CandidatesOut{}
	}
	names := slices.Clone(keys)
	global := make([]string, len(keys))
	for i, k := range keys {
		names = append(names, in.GlobalPrefix+k)
		global[i] = in.GlobalPrefix + k
	}
	return CandidatesOut{Keys: keys, Names: names, Global: global}
}

// Head is one global note read: its key as stored (with the global prefix) and its value.
type Head struct{ Key, Value string }

// CollectIn is the setup, the global prefix, the candidate keys (sorted, each once), the heads read and the facts of
// each key (a key with no entry has none).
type CollectIn struct {
	Setup        Setup
	GlobalPrefix string
	Keys         []string
	Heads        []Head
	Facts        map[string]Facts
}

// Send is a note classified as knowledge to push.
type Send struct {
	Note     Note
	Classify ClassifyOut
}

// CollectOut is the notes to push, in key order.
type CollectOut struct{ Sends []Send }

// Collect classifies each candidate that is a live global note now; a key with no head (deleted in between, or a
// pointer such as chat:1) is skipped.
func Collect(in CollectIn) CollectOut {
	heads := make(map[string]string, len(in.Heads))
	for _, h := range in.Heads {
		heads[strings.TrimPrefix(h.Key, in.GlobalPrefix)] = h.Value
	}
	var out CollectOut
	for _, k := range in.Keys {
		head, live := heads[k]
		if !live {
			continue
		}
		n := Note{Key: k, Global: true, Head: head, Facts: in.Facts[k]}
		if c := Classify(ClassifyIn{Setup: in.Setup, Note: n}); c.Send {
			out.Sends = append(out.Sends, Send{Note: n, Classify: c})
		}
	}
	return out
}
