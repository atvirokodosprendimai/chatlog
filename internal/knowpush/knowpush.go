// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package knowpush decides which kv writes are new global knowledge every live session should hear of, and makes the
// line the server appends for each to the events file the channel and the prompt hook read (queue-events.jsonl).
//
// Knowledge is a global note that is a rule (rule/), a lesson (lesson/), a known gap or a checked fact with a solution
// (known/ or fact/ with a solved_by edge out), or a solution itself (any note a solved_by edge points at). A tool note
// (tool/) never is: a session gets it at the action, when it calls that tool. A note that applies_to an island node
// (island/<name>, island/common) is that island's: only sessions that follow the node hear it. A counter note (<note
// key>/sightings, raised by kv_write inc) is never
// knowledge, whatever shelf it sits under: its value changes on every inc.
//
// Classify is the pure step; Collect joins it to the store (edges and heads, read once per write) and the clock.
package knowpush

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Prefix is the prefix of a knowledge line in the events file: no queue is named so, and an older channel reader, whose
// prefix list does not hold it, skips the line.
const Prefix = "knowledge"

// IslandNode is the prefix of an island's node key (island/common is one more node, followed as any other).
const IslandNode = "island/"

// The kinds a knowledge line carries in its meta.
const (
	KindRule     = "rule"
	KindLesson   = "lesson"
	KindKnown    = "known"
	KindFact     = "fact"
	KindSolution = "solution"
)

// ToolShelf is the first key segment of a tool note (tool/<name>): how a tool is used. It is never knowledge, neither
// when its value changes nor when a solved_by points at it: tool notes are written for the tools one session works on,
// and every other session heard each change as noise; the session that calls the tool gets its note then, from the
// pretool rag hook. The problem a solved_by names is still sent, as known or fact.
const ToolShelf = "tool"

// Note is one written note as Classify sees it: its key as stored (no global/), whether it is a global note, its head
// (the value), and its live edges one hop out and in.
type Note struct {
	Key     string
	Global  bool
	Head    string
	Out, In []store.Edge
}

// ClassifyOut is whether the note is knowledge to push, its kind, and the islands it belongs to (none: every session);
// Skip says why not when Send is false.
type ClassifyOut struct {
	Send    bool
	Kind    string
	Islands []string
	Skip    string
}

// Classify says whether a written note is new global knowledge. The caller has already kept only notes whose value or
// solution edge is new: a note rewritten with the value it holds never reaches it.
func Classify(n Note) ClassifyOut {
	if Counter(n.Key) {
		return ClassifyOut{Skip: "a counter"}
	}
	if !n.Global {
		return ClassifyOut{Skip: "a project's note"}
	}
	first, _, _ := strings.Cut(n.Key, "/")
	if first == ToolShelf {
		return ClassifyOut{Skip: "a tool note: it reaches a session when it calls the tool, never on the channel"}
	}
	solvedOut := slices.ContainsFunc(n.Out, solved)
	kind := ""
	switch first {
	case KindRule, KindLesson:
		kind = first
	case KindKnown, KindFact:
		if solvedOut {
			kind = first
		}
	}
	if kind == "" && slices.ContainsFunc(n.In, solved) {
		kind = KindSolution
	}
	if kind == "" {
		return ClassifyOut{Skip: "not a rule, lesson, solved known or fact, or a solution"}
	}
	return ClassifyOut{Send: true, Kind: kind, Islands: Islands(n.Out)}
}

// solved says the edge is a solved_by (or its older name fixed_by).
func solved(e store.Edge) bool { return store.KVRelation(e.P) == store.KVSolvedBy }

// CounterSegment is the last key segment of a counter note: <note key>/sightings, raised by kv_write inc each time the
// note is seen again.
const CounterSegment = "sightings"

// Counter says the key names a counter note: its last segment is CounterSegment and what it counts is itself a key
// with a shelf (lesson/x/sightings). tool/sightings (a note about a tool of that name) and lesson/x-sightings are not.
func Counter(key string) bool {
	note, last, ok := cutLast(key)
	return ok && last == CounterSegment && strings.Contains(note, "/")
}

// cutLast splits a key at its last "/".
func cutLast(key string) (before, last string, ok bool) {
	i := strings.LastIndexByte(key, '/')
	if i < 0 {
		return key, "", false
	}
	return key[:i], key[i+1:], true
}

// Islands are the island names the note applies_to (island/<name> or global/island/<name>), sorted, each once.
func Islands(out []store.Edge) []string {
	var names []string
	for _, e := range out {
		if e.P != "applies_to" {
			continue
		}
		rest, ok := strings.CutPrefix(strings.TrimPrefix(e.O, store.GlobalPrefix), IslandNode)
		name, _, _ := strings.Cut(rest, "/")
		if ok && name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Followed says a session whose wake follows these prefixes (follow lines: island/island_a, island/ for all; a global/
// spelling is the same) follows the island: the node island/<name> starts with one of them, as a follow line's prefix
// takes the keys it starts. An empty prefix follows nothing.
func Followed(follows []string, island string) bool {
	node := IslandNode + island
	return slices.ContainsFunc(follows, func(p string) bool {
		p = strings.TrimPrefix(p, store.GlobalPrefix)
		return p != "" && strings.HasPrefix(node, p)
	})
}

// LineMax bounds a line's item in bytes, as a queue push bounds its item.
const LineMax = 300

// Line is the one line a session is shown: "knowledge: <key> - <head>", the head's first line, cut on a character.
func Line(key, head string) string {
	head, _, _ = strings.Cut(head, "\n")
	s := "knowledge: " + key + " - " + strings.TrimSpace(head)
	if len(s) <= LineMax {
		return s
	}
	cut := LineMax - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// Event is the events-file line of one note classified as knowledge.
func Event(n Note, c ClassifyOut, at time.Time) kvq.Event {
	return kvq.Event{Project: store.GlobalProject, Prefix: Prefix, Key: n.Key, Item: Line(n.Key, n.Head),
		Kind: c.Kind, Islands: c.Islands, At: at}
}

// Store is what Collect reads: the edges of the notes and their heads (store.Store has both).
type Store interface {
	KVEdges(ctx context.Context, project string, keys []string, at time.Time) (out, in map[string][]store.Edge, err error)
	KVRead(ctx context.Context, project string, keys, prefixes []string, at time.Time) ([]store.KV, error)
}

// CollectIn is one write's candidates: global keys as stored (no global/) whose value changed or that gained a solved_by
// edge, and the time the events carry.
type CollectIn struct {
	Store Store
	Keys  []string
	At    time.Time
}

// NewLink is one link a kv_link added that was not live before: its predicate, subject (as stored, no global/), object
// (as written), the project the object lives in (o_project as written; empty: this scope), and whether it landed in the
// global notes.
type NewLink struct {
	Global            bool
	P, S, O, OProject string
}

// LinkCandidates are the notes a link call may have made knowledge: for each new global solved_by (or fixed_by), its
// subject when that is a known/ or fact/ (a rule or lesson was knowledge already, when written) and its object
// (the solution; Collect skips it when it names no global note). An object in another project (OProject) is no global
// note of that name: it is not a candidate.
func LinkCandidates(links []NewLink) []string {
	var keys []string
	for _, l := range links {
		if !l.Global || store.KVRelation(l.P) != store.KVSolvedBy {
			continue
		}
		if first, _, _ := strings.Cut(l.S, "/"); first == KindKnown || first == KindFact {
			keys = append(keys, l.S)
		}
		if l.OProject == "" {
			keys = append(keys, strings.TrimPrefix(l.O, store.GlobalPrefix))
		}
	}
	return keys
}

// Collect reads the candidates' edges and heads once and returns the knowledge events, in key order. A key that is not
// a live global note now (deleted in between, or a pointer such as chat:1) is skipped.
func Collect(ctx context.Context, in CollectIn) ([]kvq.Event, error) {
	keys := slices.Compact(slices.Sorted(slices.Values(in.Keys)))
	if len(keys) == 0 {
		return nil, nil
	}
	// an edge's object is stored as written: a global note may be named with or without global/
	names := slices.Clone(keys)
	for _, k := range keys {
		names = append(names, store.GlobalPrefix+k)
	}
	out, inEdges, err := in.Store.KVEdges(ctx, store.GlobalProject, names, time.Time{})
	if err != nil {
		return nil, err
	}
	global := make([]string, len(keys))
	for i, k := range keys {
		global[i] = store.GlobalPrefix + k // read the global notes only: a project's note of the same name is not this one
	}
	kvs, err := in.Store.KVRead(ctx, store.GlobalProject, global, nil, time.Time{})
	if err != nil {
		return nil, err
	}
	heads := map[string]string{}
	for _, kv := range kvs {
		if kv.Project == store.GlobalProject {
			heads[strings.TrimPrefix(kv.Key, store.GlobalPrefix)] = kv.Value
		}
	}
	var events []kvq.Event
	for _, k := range keys {
		head, live := heads[k]
		if !live {
			continue
		}
		n := Note{Key: k, Global: true, Head: head, Out: out[k],
			In: append(slices.Clone(inEdges[k]), inEdges[store.GlobalPrefix+k]...)}
		if c := Classify(n); c.Send {
			events = append(events, Event(n, c, in.At))
		}
	}
	return events, nil
}
