// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package attention scores the points a session keeps meeting: a point is a regex over the session's own events (the
// person's prompts, the calls that failed, the calls refused) with a constant; its weight grows with the strongest kind
// of event that hit it and with how often it was hit, and its turns count how long the assistant has not named it.
// The package is pure: the hook reads the rows and the notes and hands them in as values (docs/hooks.md, "attention").
package attention

import "regexp"

// The kinds of an event.
const (
	KindHis   = "his"   // a prompt of the person
	KindError = "error" // a tool call that failed
	KindDeny  = "deny"  // a tool call refused (by a hook, a gate, the classifier)
	KindSaid  = "said"  // an answer of the assistant: a point whose name it holds is attended at its turn
)

// The marks a tool call's stored output begins with when it did not run as asked (the hook writes them, FromRows and
// the rows read match them as prefixes, never a word anywhere in an output): FailedMark when it failed, DeniedMark when
// the classifier refused it ("[denied]" or "[denied: <reason>]"), RefusedMark when a hook refused it.
const (
	FailedMark  = "[failed] "
	DeniedMark  = "[denied"
	RefusedMark = "[refused by "
)

// Marks are the marks in the order FromRows reads them.
var Marks = []string{FailedMark, DeniedMark, RefusedMark}

// Prefix is where the attention notes live in kv (global ones under global/ too): p/<name> = "<cons> :: <regex>",
// src/<kind> = a weight; 00 is their index.
const Prefix = "attention/"

// Event is one thing that happened in the session, oldest first: its kind, its text and the turn it belongs to (the
// number of prompts so far, the first prompt's turn is 1).
type Event struct {
	Kind string
	Text string
	Turn int
}

// Point is one attention point: its name (what the assistant names to attend it), its constant and the regex matched
// case-insensitively against each event's text.
type Point struct {
	Name string
	Cons int
	RX   *regexp.Regexp
}

// In is what Score reads: the events, the points, the weight of each event kind (a kind absent weighs 0) and the
// current turn.
type In struct {
	Events []Event
	Points []Point
	Src    map[string]int
	Turn   int
}

// Item is one scored point: its name ("his: <sentence>" for a repeated prompt sentence), its weight (0..100) and the
// turns since the assistant last named it (the current turn when never).
type Item struct {
	Name   string
	Weight int
	Turns  int
}

// Out is every point that was hit, and every repeated prompt sentence, scored.
type Out struct {
	Items []Item
}

// LinesOut is what Lines makes of an Out: the two lines a prompt's context carries and the points of the first one.
type LinesOut struct {
	Attention string // "attention: W name | ..." or "attention: none from hook"
	Neglected string // "neglected: W name (T) | ..." or "neglected: none"
	Top       []Item // the items of the attention line, in its order
}

// CheckIn is a turn's last answer and the lines the hook gave for it.
type CheckIn struct {
	Answer string
	Lines  LinesOut
}

// CheckOut says whether the answer carries the lines: Missing names what it lacks ("attention:" when it has no
// attention line, then each top point it does not name); empty when it carries them.
type CheckOut struct {
	Missing []string
}

// Row is one hook row of the session as the store keeps it (internal/store events), the shape FromRows reads: the
// hook event that wrote it, its input and its output.
type Row struct {
	Event  string
	Input  string
	Output string
}

// RowsIn is the session's rows, oldest first, and Skip, which says a prompt is machine text (the harness's own words, not
// the person's): nil skips none. The shell builds it from the pattern chatlog score skips, so there is one list.
type RowsIn struct {
	Rows []Row
	Skip func(prompt string) bool
}

// RowsOut is the events the rows hold and the turn the last of them is in.
type RowsOut struct {
	Events []Event
	Turn   int
}

// Note is one note under the attention prefix, its key with the prefix cut ("p/<name>", "src/<kind>", "00").
type Note struct {
	Key   string
	Value string
}

// NotesIn is the notes under the attention prefix.
type NotesIn struct {
	Notes []Note
}

// NotesOut is the points and the source weights the notes hold, and the keys (as given) of the notes that do not read.
type NotesOut struct {
	Points []Point
	Src    map[string]int
	Bad    []string
}
