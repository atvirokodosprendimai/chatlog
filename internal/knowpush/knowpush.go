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
// This is the shell: the decisions (Classify, Scopes, Line, LinkCandidates, which notes a write reads and which of them
// are live knowledge) are the pure T in internal/knowpush/domain; translate.go maps the roles, the store's edges and
// notes into its In values. Collect joins it to the store (edges and heads, read once per write) and the clock.
package knowpush

import (
	"context"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// Prefix is the prefix of a knowledge line in the events file: no queue is named so, and an older channel reader, whose
// prefix list does not hold it, skips the line.
const Prefix = domain.Prefix

// KindSolution is the kind of a note a solved_by edge points at; any other knowledge line's kind is its shelf, the
// knowledge prefix it sits under without its last "/".
const KindSolution = domain.KindSolution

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
type ClassifyOut = domain.ClassifyOut

// Classify says whether a written note is new global knowledge under the roles r. The caller has already kept only notes
// whose value or solution edge is new: a note rewritten with the value it holds never reaches it.
func Classify(r system.Roles, n Note) ClassifyOut {
	return domain.Classify(classifyIn(r, n))
}

// CounterSegment is the last key segment of a counter note: <note key>/sightings, raised by kv_write inc each time the
// note is seen again.
const CounterSegment = domain.CounterSegment

// Counter says the key names a counter note: its last segment is CounterSegment and what it counts is itself a key
// with a shelf (memo/x/sightings). A one-segment shelf's note of that name (kit/sightings) and memo/x-sightings are not.
func Counter(key string) bool { return domain.Counter(domain.CounterIn{Key: key}).Counter }

// Scopes are the scope names the note links to by the scope_edge word (<scope><name> or global/<scope><name>), sorted,
// each once; none when the scope role holds no prefix. The nodes are the wake's (wake.ScopeNodes): one filter for the
// wake and the channel.
func Scopes(r system.Roles, out []store.Edge) []string {
	return domain.ScopeNames(domain.ScopeNamesIn{Scope: r.Prefix("scope"), Nodes: wake.ScopeNodes(out, r)}).Names
}

// Followed says a session whose wake follows these prefixes (follow lines such as <scope><name>, or <scope> for all; a
// global/ spelling is the same) follows the scope name: the wake's test (wake.Followed) on the node <scope><name>. With
// no scope role there is no node to follow. It stays in the shell: the test is the wake's own, shared, not copied.
func Followed(r system.Roles, follows []string, name string) bool {
	scope := r.Prefix("scope")
	return scope != "" && wake.Followed(follows, scope+name)
}

// LineMax bounds a line's item in bytes, as a queue push bounds its item.
const LineMax = domain.LineMax

// Line is the one line a session is shown: "knowledge: <key> - <head>", the head's first line, cut on a character.
func Line(key, head string) string { return domain.Line(domain.LineIn{Key: key, Head: head}).Line }

// Event is the events-file line of one note classified as knowledge (kvq.Event.Scopes; its JSON key stays islands).
func Event(n Note, c ClassifyOut, at time.Time) kvq.Event { return eventOf(n.Key, n.Head, c, at) }

// eventOf is the events-file line of the note with this key and head.
func eventOf(key, head string, c ClassifyOut, at time.Time) kvq.Event {
	return kvq.Event{Project: store.GlobalProject, Prefix: Prefix, Key: key, Item: Line(key, head),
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
	return domain.LinkCandidates(linkCandidatesIn(r, links)).Keys
}

// Collect reads the candidates' edges and heads once and returns the knowledge events, in key order. A key that is not
// a live global note now (deleted in between, or a pointer such as chat:1) is skipped.
func Collect(ctx context.Context, in CollectIn) ([]kvq.Event, error) {
	c := domain.Candidates(domain.CandidatesIn{Keys: in.Keys, GlobalPrefix: store.GlobalPrefix})
	if len(c.Keys) == 0 {
		return nil, nil
	}
	out, inEdges, err := in.Store.KVEdges(ctx, store.GlobalProject, c.Names, time.Time{})
	if err != nil {
		return nil, err
	}
	kvs, err := in.Store.KVRead(ctx, store.GlobalProject, c.Global, nil, time.Time{}) // the global notes only: a project's note of the same name is not this one
	if err != nil {
		return nil, err
	}
	var events []kvq.Event
	for _, s := range domain.Collect(collectIn(in.Roles, c.Keys, out, inEdges, kvs)).Sends {
		events = append(events, eventOf(s.Note.Key, s.Note.Head, s.Classify, in.At))
	}
	return events, nil
}
