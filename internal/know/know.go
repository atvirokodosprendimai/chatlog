// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package know reads the user's own rules out of the notes (kv) and applies them: the matchers behind the hook pieces
// notes, prompt, karma, check and context. It knows key shapes, never content: a new rule is a kv_write, not a code
// change. Everything here is pure over notes, a tool call or a transcript file; the hook package does the I/O.
//
// A situation is a cause and its consequence, a program in the plain sense: <situations><g> holds "what | move";
// <situations><g>/sig/<n> = "TOOLRX :: INRX" fires it when a tool call looks like that, <situations><g>/words/<n> = a
// regex fires it when a prompt does; the keys linked to <situations><g> are the rules that come with it. The prefixes
// (<situations>, <hooks>, the library shelves) are roles (internal/system): Shelves asks a system.Roles for them.
package know

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/know/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Shelves are the key shapes know reads, from the roles (a zero Shelves reads every default).
type Shelves struct{ Roles system.Roles }

// Prompt is the shelf whose every value is printed with each prompt: <hooks>prompt/.
func (s Shelves) Prompt() string { return s.Roles.Prefix("hooks") + "prompt/" }

// Sit is the situations prefix: <situations><g>, <g>/sig/<n>, <g>/words/<n>, <g>/on/<n>, <g>/armed, <g>/done, <g>/recall.
func (s Shelves) Sit() string { return s.Roles.Prefix("situations") }

// Check is the shelf of the check notes: <hooks>check/ holds skip/<n>, change/<n>, bare, rule/<n>.
func (s Shelves) Check() string { return s.Roles.Prefix("hooks") + "check/" }

// RecallKey is the note that names an object whose linked notes come, values and all, when <situations><g> fires by a
// prompt's words: <situations><g>/recall = <obj> prints every note linked to <obj>. Without it a situation prints the
// keys of its own links only.
func (s Shelves) RecallKey(group string) string { return s.Sit() + group + "/recall" }

// Linked is the notes linked to obj as a prompt prints them: one line each, a stale one marked.
func Linked(obj string, rows []store.KV) string {
	return domain.LinkedText(domain.LinkedTextIn{Obj: obj, Rows: notesOf(rows)}).Text
}

// Recall: what a prompt's own words fetch from the notes. Measured on real notes: the right note for a five-word question
// scored 0.45 and noise for a two-word reply 0.48, so the cut ranks and short replies are skipped.
const (
	MinScore = domain.MinScore
	Top      = domain.Top
	MinWords = domain.MinWords
)

// Sig is one signature of a situation: the tool (a full match on its name) and a pattern for its input.
type Sig = domain.Sig

// Word is one prompt pattern of a situation.
type Word = domain.Word

// ToolPattern and InputPattern are the two pattern forms of the notes, for the other readers of rules (the gates).
func ToolPattern(s string) (*regexp.Regexp, error) {
	out, err := domain.ToolRX(domain.PatternIn{Src: s})
	return out.RX, err
}

func InputPattern(s string) (*regexp.Regexp, error) {
	out, err := domain.InputRX(domain.PatternIn{Src: s})
	return out.RX, err
}

// ParseSigs reads the signatures out of notes (<situations><g>/sig/<n>; other keys are ignored), in key order. bad names
// the keys whose value does not read as "TOOLRX :: INRX" with two patterns Go's RE2 accepts (no lookahead or
// backreference).
func (s Shelves) ParseSigs(kvs []store.KV) (sigs []Sig, bad []string) {
	out := domain.ParseSigs(domain.ParseIn{Sit: s.Sit(), Notes: notesOf(kvs)})
	return out.Sigs, out.Bad
}

// MatchSigs returns the groups with a signature that fits the call, each once, in key order.
func MatchSigs(sigs []Sig, tool, text string) []string {
	return domain.MatchSigs(domain.MatchSigsIn{Sigs: sigs, Tool: tool, Text: text}).Groups
}

// ParseWords reads the prompt patterns (<situations><g>/words/<n>) out of notes, case-insensitive; bad as in ParseSigs.
func (s Shelves) ParseWords(kvs []store.KV) (words []Word, bad []string) {
	out := domain.ParseWords(domain.ParseIn{Sit: s.Sit(), Notes: notesOf(kvs)})
	return out.Words, out.Bad
}

// MatchWords returns the groups with a pattern that fits the prompt, each once, in key order.
func MatchWords(words []Word, prompt string) []string {
	return domain.MatchWords(domain.MatchWordsIn{Words: words, Prompt: prompt}).Groups
}

// ToolText is what a signature is matched against: the command itself for Bash (so a newline is a newline and ^ a line
// start), the input's JSON for any other tool.
func ToolText(tool string, input json.RawMessage) string {
	return domain.ToolText(domain.ToolTextIn{Tool: tool, Input: input}).Text
}

// BashCommand is a Bash call's command, "" for another tool, for none, or for an input that does not parse.
func BashCommand(tool string, input json.RawMessage) string {
	return domain.BashCommand(domain.ToolTextIn{Tool: tool, Input: input}).Command
}

// Situation is the line of one recognised situation: its note (what | move) and the keys of the rules linked to it.
func (s Shelves) Situation(group, what string, linked []string) string {
	return domain.Situation(domain.SituationIn{Sit: s.Sit(), Group: group, What: what, Linked: linked}).Line
}

// SituationCall is the block of the situations a tool call fits, one Situation line each, in the roles' own words.
func (s Shelves) SituationCall(lines []string) string {
	return s.Roles.Text("situation-call", map[string]string{"situations": strings.Join(lines, " || ")})
}

// Lib is a library a situation brings: its name and the prefix its lines are read under (ending in "/").
type Lib = domain.Lib

// Libs names the libraries among the linked keys, each once, in key order. With a legend (the library_legend role) a
// key <legend><n> brings <library><n>/ of every library shelf; without one a key <library><n> brings <library><n>/. A
// name is not empty and holds no "/". No library shelf (the default): no library.
func (s Shelves) Libs(linked []string) []Lib {
	return domain.Libs(domain.LibsIn{Linked: linked, Libraries: s.Roles.List("library"), Legend: s.Roles.Prefix("library_legend")}).Libs
}

// LibText is a library printed whole: every note under lib.Under, one line.
func (s Shelves) LibText(lib Lib, kvs []store.KV) string {
	return domain.LibText(domain.LibTextIn{Lib: lib, Notes: notesOf(kvs)}).Text
}

// Notes is the always-on lines: every value under <hooks>prompt/, in key order.
func (s Shelves) Notes(kvs []store.KV) string {
	return domain.Notes(domain.NotesIn{Prompt: s.Prompt(), Notes: notesOf(kvs)}).Text
}

// WantRecall says whether a prompt carries enough words to search the notes with.
func WantRecall(prompt string) bool {
	return domain.WantRecall(domain.WantRecallIn{Prompt: prompt}).Want
}

// PickRecall keeps the hits worth printing: not under a recall_skip shelf and not the always-on notes (already
// printed), at or over MinScore, the first Top.
func (s Shelves) PickRecall(hits []search.KVHit) []search.KVHit {
	keep := domain.PickRecall(domain.PickRecallIn{Hits: hitsOf(hits), Skip: s.Roles.List("recall_skip"), Prompt: s.Prompt()}).Keep
	var out []search.KVHit
	for _, i := range keep {
		out = append(out, hits[i])
	}
	return out
}

// Recall prints the picked hits, and under them a line naming the stale ones: a note that went old must be checked
// against the source, then rewritten or deleted.
func Recall(hits []search.KVHit) string {
	return domain.Recall(domain.RecallIn{Hits: hitsOf(hits)}).Text
}
