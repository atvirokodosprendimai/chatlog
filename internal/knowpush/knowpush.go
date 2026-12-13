// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package knowpush decides which kv writes are new global knowledge every live session should hear of, and makes the
// line the server appends for each to the events file the channel and the prompt hook read (queue-events.jsonl).
//
// Which shelves hold knowledge is the memory's say (docs/system.md): knowledge is a global note under a prefix of the
// knowledge role, and when that prefix is also one of knowledge_solved, only once a solved_by edge leads out of it; or
// a solution itself (any note a solved_by edge points at). A note under the tools prefix never is: a session gets it at
// the action, when it calls that tool. A note linked by the scope_edge word to a scope node (<scope><name>) is that
// scope's: only sessions that follow the node hear it; with no scope role no note is scoped. A counter note (<note
// key>/sightings, raised by kv_write inc) is never knowledge, whatever shelf it sits under: its value changes on every
// inc.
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
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// Prefix is the prefix of a knowledge line in the events file: no queue is named so, and an older channel reader, whose
// prefix list does not hold it, skips the line.
const Prefix = "knowledge"

// KindSolution is the kind of a note a solved_by edge points at; any other knowledge line's kind is its shelf, the
// knowledge prefix it sits under without its last "/".
const KindSolution = "solution"

// Note is one written note as Classify sees it: its key as stored (no global/), whether it is a global note, its head
// (the value), and its live edges one hop out and in.
type Note struct {
	Key     string
	Global  bool
	Head    string
	Out, In []store.Edge
}

// ClassifyOut is whether the note is knowledge to push, its kind, and the scopes it belongs to (none: every session);
// Skip says why not when Send is false.
type ClassifyOut struct {
	Send   bool
	Kind   string
	Scopes []string
	Skip   string
}

// Classify says whether a written note is new global knowledge under the roles r. The caller has already kept only notes
// whose value or solution edge is new: a note rewritten with the value it holds never reaches it.
func Classify(r system.Roles, n Note) ClassifyOut {
	if Counter(n.Key) {
		return ClassifyOut{Skip: "a counter"}
	}
	if !n.Global {
		return ClassifyOut{Skip: "a project's note"}
	}
	if tools := r.Prefix("tools"); tools != "" && strings.HasPrefix(n.Key, tools) {
		return ClassifyOut{Skip: "a tool note: it reaches a session when it calls the tool, never on the channel"}
	}
	kind := ""
	if shelf := shelfOf(r.List("knowledge"), n.Key); shelf != "" &&
		(!r.HasPrefix("knowledge_solved", n.Key) || slices.ContainsFunc(n.Out, solved)) {
		kind = strings.TrimSuffix(shelf, "/")
	}
	if kind == "" && slices.ContainsFunc(n.In, solved) {
		kind = KindSolution
	}
	if kind == "" {
		return ClassifyOut{Skip: "not under a knowledge prefix (with a solution where one is needed), nor a solution"}
	}
	return ClassifyOut{Send: true, Kind: kind, Scopes: Scopes(r, n.Out)}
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

// solved says the edge is a solved_by (or its older name fixed_by).
func solved(e store.Edge) bool { return store.KVRelation(e.P) == store.KVSolvedBy }

// CounterSegment is the last key segment of a counter note: <note key>/sightings, raised by kv_write inc each time the
// note is seen again.
const CounterSegment = "sightings"

// Counter says the key names a counter note: its last segment is CounterSegment and what it counts is itself a key
// with a shelf (memo/x/sightings). A one-segment shelf's note of that name (kit/sightings) and memo/x-sightings are not.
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

// Scopes are the scope names the note links to by the scope_edge word (<scope><name> or global/<scope><name>), sorted,
// each once; none when the scope role holds no prefix. The nodes are the wake's (wake.ScopeNodes): one filter for the
// wake and the channel.
func Scopes(r system.Roles, out []store.Edge) []string {
	nodes := wake.ScopeNodes(out, r)
	if len(nodes) == 0 {
		return nil
	}
	names := make([]string, len(nodes))
	for i, node := range nodes {
		names[i] = strings.TrimPrefix(node, r.Prefix("scope"))
	}
	return names
}

// Followed says a session whose wake follows these prefixes (follow lines such as <scope><name>, or <scope> for all; a
// global/ spelling is the same) follows the scope name: the wake's test (wake.Followed) on the node <scope><name>. With
// no scope role there is no node to follow.
func Followed(r system.Roles, follows []string, name string) bool {
	scope := r.Prefix("scope")
	return scope != "" && wake.Followed(follows, scope+name)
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

// Event is the events-file line of one note classified as knowledge (kvq.Event.Scopes; its JSON key stays islands).
func Event(n Note, c ClassifyOut, at time.Time) kvq.Event {
	return kvq.Event{Project: store.GlobalProject, Prefix: Prefix, Key: n.Key, Item: Line(n.Key, n.Head),
		Kind: c.Kind, Scopes: c.Scopes, At: at}
}

// Store is what Collect reads: the edges of the notes and their heads (store.Store has both).
type Store interface {
	KVEdges(ctx context.Context, project string, keys []string, at time.Time) (out, in map[string][]store.Edge, err error)
	KVRead(ctx context.Context, project string, keys, prefixes []string, at time.Time) ([]store.KV, error)
}

// CollectIn is one write's candidates: global keys as stored (no global/) whose value changed or that gained a solved_by
// edge, the time the events carry, and the roles that say which shelves are knowledge (zero: the defaults).
type CollectIn struct {
	Store Store
	Keys  []string
	At    time.Time
	Roles system.Roles
}

// NewLink is one link a kv_link added that was not live before: its predicate, subject (as stored, no global/), object
// (as written), the project the object lives in (o_project as written; empty: this scope), and whether it landed in the
// global notes.
type NewLink struct {
	Global            bool
	P, S, O, OProject string
}

// LinkCandidates are the notes a link call may have made knowledge: for each new global solved_by (or fixed_by), its
// subject when that sits under a knowledge_solved prefix (any other knowledge note was knowledge already, when written)
// and its object (the solution; Collect skips it when it names no global note). An object in another project (OProject)
// is no global note of that name: it is not a candidate.
func LinkCandidates(r system.Roles, links []NewLink) []string {
	var keys []string
	for _, l := range links {
		if !l.Global || store.KVRelation(l.P) != store.KVSolvedBy {
			continue
		}
		if r.HasPrefix("knowledge_solved", l.S) {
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
		if c := Classify(in.Roles, n); c.Send {
			events = append(events, Event(n, c, in.At))
		}
	}
	return events, nil
}
