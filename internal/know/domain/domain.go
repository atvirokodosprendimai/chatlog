// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/know: over plain values (notes as key, value, body and time; the shelf
// prefixes of the roles; a transcript's lines; a tool call) it reads the user's rules out of the notes and applies them:
// the signatures, prompt words and event patterns, the recall picked for a prompt, the library names, the notes printed
// whole, the turn read from a transcript's lines, the audit of a turn, the context meter. It reads no store, role set,
// clock or file; the shell (internal/know) reads them and maps them in with translate.go.
//
// Intent: the matchers behind the hook pieces know key shapes, never content. Invariants: every exported func takes one
// In by value and returns one Out (and an error where it can fail); the same In gives the same Out; time comes in as a
// value. Promise: the texts and the order of everything printed are the ones internal/know gave before the split.
package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Note is one note as the pure T sees it: the shell maps a store row into it.
type Note struct {
	Key, Value, Body string
	Time             time.Time
	Stale            bool   // set by the store's read: the note went old
	Age              string // how old, as the store says it
}

// Hit is a note found by meaning: its value, the cosine score, and whether it went stale (Age says how old).
type Hit struct {
	Key, Value string
	Score      float32
	Stale      bool
	Age        string
}

// Recall: what a prompt's own words fetch from the notes. Measured on real notes: the right note for a five-word question
// scored 0.45 and noise for a two-word reply 0.48, so the cut ranks and short replies are skipped.
const (
	MinScore = 0.42
	Top      = 3
	MinWords = 3
)

// Sig is one signature of a situation: the tool (a full match on its name) and a pattern for its input.
type Sig struct {
	Group string
	Tool  *regexp.Regexp
	In    *regexp.Regexp
}

// Word is one prompt pattern of a situation.
type Word struct {
	Group string
	RX    *regexp.Regexp
}

// PatternIn is the source of a pattern as a note writes it.
type PatternIn struct{ Src string }

// PatternOut is the compiled pattern.
type PatternOut struct{ RX *regexp.Regexp }

// ToolRX compiles a pattern that must match a whole tool name.
func ToolRX(in PatternIn) (PatternOut, error) {
	rx, err := regexp.Compile(`^(?:` + in.Src + `)$`)
	return PatternOut{RX: rx}, err
}

// InputRX compiles an input pattern: case-insensitive, ^ and $ at each line.
func InputRX(in PatternIn) (PatternOut, error) {
	rx, err := regexp.Compile(`(?im)` + in.Src)
	return PatternOut{RX: rx}, err
}

// ParseIn is the situations prefix and the notes to read the patterns of a situation out of (other keys are ignored).
type ParseIn struct {
	Sit   string
	Notes []Note
}

// groupKey matches <sit><g>/<rest> and captures <g>; rest is a pattern of the code's own layout.
func groupKey(sit, rest string) *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(sit) + `([^/]+)/` + rest + `$`)
}

// ParseSigsOut is the signatures in key order; Bad names the keys whose value does not read as "TOOLRX :: INRX" with two
// patterns Go's RE2 accepts (no lookahead or backreference).
type ParseSigsOut struct {
	Sigs []Sig
	Bad  []string
}

// ParseSigs reads the signatures (<sit><g>/sig/<n>) out of the notes, in key order.
func ParseSigs(in ParseIn) ParseSigsOut {
	var out ParseSigsOut
	sigKey := groupKey(in.Sit, `sig/[^/]+`)
	for _, e := range in.Notes {
		m := sigKey.FindStringSubmatch(e.Key)
		if m == nil {
			continue
		}
		parts := strings.SplitN(e.Value, " :: ", 2)
		if len(parts) != 2 {
			out.Bad = append(out.Bad, e.Key)
			continue
		}
		t, err1 := ToolRX(PatternIn{Src: strings.TrimSpace(parts[0])})
		i, err2 := InputRX(PatternIn{Src: strings.TrimSpace(parts[1])})
		if err1 != nil || err2 != nil {
			out.Bad = append(out.Bad, e.Key)
			continue
		}
		out.Sigs = append(out.Sigs, Sig{m[1], t.RX, i.RX})
	}
	return out
}

// MatchSigsIn is the signatures and the tool call: the tool's name and the text a signature is matched against.
type MatchSigsIn struct {
	Sigs       []Sig
	Tool, Text string
}

// MatchOut is the groups that fit, each once, in key order; nil when none.
type MatchOut struct{ Groups []string }

// MatchSigs returns the groups with a signature that fits the call.
func MatchSigs(in MatchSigsIn) MatchOut {
	var hit []string
	for _, s := range in.Sigs {
		if !slices.Contains(hit, s.Group) && s.Tool.MatchString(in.Tool) && s.In.MatchString(in.Text) {
			hit = append(hit, s.Group)
		}
	}
	return MatchOut{Groups: hit}
}

// ParseWordsOut is the prompt patterns in key order; Bad as in ParseSigsOut.
type ParseWordsOut struct {
	Words []Word
	Bad   []string
}

// ParseWords reads the prompt patterns (<sit><g>/words/<n>) out of the notes, case-insensitive.
func ParseWords(in ParseIn) ParseWordsOut {
	var out ParseWordsOut
	wordsKey := groupKey(in.Sit, `words/[^/]+`)
	for _, e := range in.Notes {
		m := wordsKey.FindStringSubmatch(e.Key)
		if m == nil {
			continue
		}
		rx, err := regexp.Compile(`(?i)` + e.Value)
		if err != nil || strings.TrimSpace(e.Value) == "" {
			out.Bad = append(out.Bad, e.Key)
			continue
		}
		out.Words = append(out.Words, Word{m[1], rx})
	}
	return out
}

// MatchWordsIn is the prompt patterns and a prompt.
type MatchWordsIn struct {
	Words  []Word
	Prompt string
}

// MatchWords returns the groups with a pattern that fits the prompt.
func MatchWords(in MatchWordsIn) MatchOut {
	var hit []string
	for _, w := range in.Words {
		if !slices.Contains(hit, w.Group) && w.RX.MatchString(in.Prompt) {
			hit = append(hit, w.Group)
		}
	}
	return MatchOut{Groups: hit}
}

// ToolTextIn is a tool call: its name and its input as the transcript holds it.
type ToolTextIn struct {
	Tool  string
	Input json.RawMessage
}

// ToolTextOut is what a signature is matched against.
type ToolTextOut struct{ Text string }

// ToolText is the command itself for Bash (so a newline is a newline and ^ a line start), the input's JSON, compacted,
// for any other tool.
func ToolText(in ToolTextIn) ToolTextOut {
	if c := BashCommand(in).Command; c != "" {
		return ToolTextOut{Text: c}
	}
	return ToolTextOut{Text: compact(in.Input)}
}

// BashCommandOut is a Bash call's command.
type BashCommandOut struct{ Command string }

// BashCommand is a Bash call's command, "" for another tool, for none, or for an input that does not parse.
func BashCommand(in ToolTextIn) BashCommandOut {
	var v struct {
		Command string `json:"command"`
	}
	if in.Tool != "Bash" || json.Unmarshal(in.Input, &v) != nil {
		return BashCommandOut{}
	}
	return BashCommandOut{Command: v.Command}
}

func compact(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

// LinkedTextIn is an object and the notes linked to it, as a prompt prints them.
type LinkedTextIn struct {
	Obj  string
	Rows []Note
}

// LinkedTextOut is the block printed.
type LinkedTextOut struct{ Text string }

// LinkedText is the notes linked to obj, one line each, a stale one marked.
func LinkedText(in LinkedTextIn) LinkedTextOut {
	lines := []string{"What kv knows about " + in.Obj + " (linked to it; read before the first act, a note is a pointer, check it):"}
	for _, r := range in.Rows {
		mark := ""
		if r.Stale {
			mark = " (STALE " + r.Age + ")"
		}
		lines = append(lines, r.Key+mark+": "+r.Value)
	}
	return LinkedTextOut{Text: strings.Join(lines, "\n")}
}

// SituationIn is a situation's group, its note (what | move) and the keys of the rules linked to it.
type SituationIn struct {
	Sit, Group, What string
	Linked           []string
}

// SituationOut is the line of one recognised situation.
type SituationOut struct{ Line string }

// Situation is the line of one recognised situation: its note (what | move) and the keys of the rules linked to it.
func Situation(in SituationIn) SituationOut {
	line := in.Sit + in.Group
	if in.What != "" {
		line += " " + in.What
	}
	if len(in.Linked) > 0 {
		line += " | rules: " + strings.Join(in.Linked, " ")
	}
	return SituationOut{Line: line}
}

// Lib is a library a situation brings: its name and the prefix its lines are read under (ending in "/").
type Lib struct{ Name, Under string }

// LibsIn is the keys linked to a situation, the library shelves and the legend prefix ("" holds none).
type LibsIn struct {
	Linked, Libraries []string
	Legend            string
}

// LibsOut is the libraries named, each once, in key order.
type LibsOut struct{ Libs []Lib }

// Libs names the libraries among the linked keys, each once, in key order. With a legend a key <legend><n> brings
// <library><n>/ of every library shelf; without one a key <library><n> brings <library><n>/. A name is not empty and
// holds no "/". No library shelf: no library.
func Libs(in LibsIn) LibsOut {
	var out []Lib
	add := func(l Lib) {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, k := range in.Linked {
		if in.Legend != "" {
			if n, ok := strings.CutPrefix(k, in.Legend); ok && libName(n) {
				for _, l := range in.Libraries {
					add(Lib{n, l + n + "/"})
				}
			}
			continue
		}
		for _, l := range in.Libraries {
			if n, ok := strings.CutPrefix(k, l); ok && libName(n) {
				add(Lib{n, l + n + "/"})
			}
		}
	}
	return LibsOut{Libs: out}
}

func libName(n string) bool { return n != "" && !strings.Contains(n, "/") }

// LibTextIn is a library and every note under its prefix.
type LibTextIn struct {
	Lib   Lib
	Notes []Note
}

// LibTextOut is the library printed whole, in one line.
type LibTextOut struct{ Text string }

// LibText is a library printed whole: every note under lib.Under, one line.
func LibText(in LibTextIn) LibTextOut {
	parts := make([]string, len(in.Notes))
	for i, e := range in.Notes {
		parts[i] = e.Key + ": " + e.Value
	}
	return LibTextOut{Text: strings.TrimSuffix(in.Lib.Under, "/") + " (loaded once this session): " + strings.Join(parts, " ;; ")}
}

// NotesIn is the always-on prefix (<hooks>prompt/) and the notes.
type NotesIn struct {
	Prompt string
	Notes  []Note
}

// NotesOut is the always-on lines, one per note, in key order.
type NotesOut struct{ Text string }

// Notes is the always-on lines: every value under the prompt prefix, in key order.
func Notes(in NotesIn) NotesOut {
	var lines []string
	for _, e := range in.Notes {
		if strings.HasPrefix(e.Key, in.Prompt) {
			lines = append(lines, e.Key+": "+e.Value)
		}
	}
	return NotesOut{Text: strings.Join(lines, "\n")}
}

// WantRecallIn is a prompt.
type WantRecallIn struct{ Prompt string }

// WantRecallOut says whether the prompt carries enough words to search the notes with.
type WantRecallOut struct{ Want bool }

// WantRecall says whether a prompt carries enough words (MinWords) to search the notes with.
func WantRecall(in WantRecallIn) WantRecallOut {
	return WantRecallOut{Want: len(strings.Fields(in.Prompt)) >= MinWords}
}

// PickRecallIn is the hits, the recall_skip shelves and the always-on prefix (<hooks>prompt/).
type PickRecallIn struct {
	Hits   []Hit
	Skip   []string
	Prompt string
}

// PickRecallOut is the indexes of the hits worth printing, in order.
type PickRecallOut struct{ Keep []int }

// PickRecall keeps the hits worth printing: not under a skip shelf and not the always-on notes (already printed), at or
// over MinScore, the first Top.
func PickRecall(in PickRecallIn) PickRecallOut {
	var out PickRecallOut
	for i, h := range in.Hits {
		skipped := slices.ContainsFunc(in.Skip, func(p string) bool { return strings.HasPrefix(h.Key, p) })
		if skipped || strings.HasPrefix(h.Key, in.Prompt) || h.Score < MinScore {
			continue
		}
		if out.Keep = append(out.Keep, i); len(out.Keep) == Top {
			break
		}
	}
	return out
}

// RecallIn is the picked hits.
type RecallIn struct{ Hits []Hit }

// RecallOut is the recall block; "" when there is no hit.
type RecallOut struct{ Text string }

// Recall prints the picked hits, and under them a line naming the stale ones: a note that went old must be checked
// against the source, then rewritten or deleted.
func Recall(in RecallIn) RecallOut {
	if len(in.Hits) == 0 {
		return RecallOut{}
	}
	lines := []string{"kv for your words (a hit is a pointer, not the state: check it before saying it):"}
	var stale []string
	for _, h := range in.Hits {
		mark := ""
		if h.Stale {
			mark = " (STALE " + h.Age + ")"
			stale = append(stale, h.Key)
		}
		lines = append(lines, fmt.Sprintf("%.2f %s%s: %s", h.Score, h.Key, mark, h.Value))
	}
	if len(stale) > 0 {
		lines = append(lines, "STALE NOTES TOUCH THIS PROMPT: check "+strings.Join(stale, ", ")+" against the source (git, host, code) before acting or saying it; then rewrite or delete the note in the same kv_write.")
	}
	return RecallOut{Text: strings.Join(lines, "\n")}
}
