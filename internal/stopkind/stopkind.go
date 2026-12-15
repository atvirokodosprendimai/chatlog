// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package stopkind judges the blocks of a turn's last answer by their kind (problem:, solution:, neutral:) against the
// turn's kv calls and the known solutions of each problem key. It is pure: the steps are in stopkind_words.md.
package stopkind

// The kinds a block opens with.
const (
	Problem  = "problem"
	Solution = "solution"
	Neutral  = "neutral"
)

// MaxSolutions is how many solutions of one problem a reason carries; SolHead bounds a solution's head there, in bytes.
const (
	MaxSolutions = 3
	SolHead      = 200
)

// DefaultLead is the line prefixes (lowercase) an answer's lead may hold without a kind: the lines a session writes
// before its first block.
var DefaultLead = []string{"attention:", "neglected:", "sit/"}

// Block is one block of an answer: its place (from 1), its kind ("" none), its key (problem and solution, normalised;
// "" none) and its lines, the kind line first.
type Block struct {
	N    int
	Kind string
	Key  string
	Text string
}

// SplitIn is an answer and the lead prefixes (nil: DefaultLead).
type SplitIn struct {
	Answer string
	Lead   []string
}

// SplitOut is the answer's blocks in order.
type SplitOut struct {
	Blocks []Block
}

// Split cuts an answer into its blocks (stopkind_words.md, "Split").
func Split(in SplitIn) SplitOut {
	return SplitOut{}
}

// Link is one link a kv_link call of the turn added.
type Link struct {
	S, P, O string
}

// Call is one call of the turn as the kind check reads it: the kv keys it read, the keys it set or deleted, the links
// it added. A call of another tool has none of them.
type Call struct {
	Tool  string
	Read  []string
	Wrote []string
	Links []Link
}

// Sol is one known solution of a problem: its key (as the edge names it), its note's head ("" none), the note's time in
// unix seconds and how many links the note has, both ways.
type Sol struct {
	Key   string
	Head  string
	Time  int64
	Links int
}

// In is the answer, the lead prefixes (nil: DefaultLead), the turn's calls and, by problem key (Norm), every solution the
// shell read; a key absent or empty has none.
type In struct {
	Answer    string
	Lead      []string
	Calls     []Call
	Solutions map[string][]Sol
}

// Out is the verdict: Block when any finding, Reason the findings, Count how many.
type Out struct {
	Block  bool
	Reason string
	Count  int
}

// Judge checks every block of the answer (stopkind_words.md, "Judge").
func Judge(in In) Out {
	return Out{}
}

// Norm is a key as the kind check compares it: global/ and an @label cut (stopkind_words.md, "Norm").
func Norm(key string) string {
	return key
}

// Evidence says whether a text holds a proof: a sha, an rc or exit line, a count, a run or #number.
func Evidence(text string) bool {
	return false
}

// Rank is the solutions in the order a reason gives them (stopkind_words.md, "Rank"), a sorted copy.
func Rank(sols []Sol) []Sol {
	return sols
}
