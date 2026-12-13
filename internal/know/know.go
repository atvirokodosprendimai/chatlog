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
	"fmt"
	"regexp"
	"slices"
	"strings"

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

// groupKey matches <situations><g>/<rest> and captures <g>; rest is a pattern of the code's own layout.
func (s Shelves) groupKey(rest string) *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(s.Sit()) + `([^/]+)/` + rest + `$`)
}

// Linked is the notes linked to obj as a prompt prints them: one line each, a stale one marked.
func Linked(obj string, rows []store.KV) string {
	lines := []string{"What kv knows about " + obj + " (linked to it; read before the first act, a note is a pointer, check it):"}
	for _, r := range rows {
		mark := ""
		if r.Stale {
			mark = " (STALE " + r.Age + ")"
		}
		lines = append(lines, r.Key+mark+": "+r.Value)
	}
	return strings.Join(lines, "\n")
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

// toolRX compiles a pattern that must match a whole tool name.
func toolRX(s string) (*regexp.Regexp, error) { return regexp.Compile(`^(?:` + s + `)$`) }

// inRX compiles an input pattern: case-insensitive, ^ and $ at each line.
func inRX(s string) (*regexp.Regexp, error) { return regexp.Compile(`(?im)` + s) }

// ToolPattern and InputPattern are the two pattern forms of the notes, for the other readers of rules (the gates).
func ToolPattern(s string) (*regexp.Regexp, error)  { return toolRX(s) }
func InputPattern(s string) (*regexp.Regexp, error) { return inRX(s) }

// ParseSigs reads the signatures out of notes (<situations><g>/sig/<n>; other keys are ignored), in key order. bad names
// the keys whose value does not read as "TOOLRX :: INRX" with two patterns Go's RE2 accepts (no lookahead or
// backreference).
func (s Shelves) ParseSigs(kvs []store.KV) (sigs []Sig, bad []string) {
	sigKey := s.groupKey(`sig/[^/]+`)
	for _, e := range kvs {
		m := sigKey.FindStringSubmatch(e.Key)
		if m == nil {
			continue
		}
		parts := strings.SplitN(e.Value, " :: ", 2)
		if len(parts) != 2 {
			bad = append(bad, e.Key)
			continue
		}
		t, err1 := toolRX(strings.TrimSpace(parts[0]))
		in, err2 := inRX(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil {
			bad = append(bad, e.Key)
			continue
		}
		sigs = append(sigs, Sig{m[1], t, in})
	}
	return sigs, bad
}

// MatchSigs returns the groups with a signature that fits the call, each once, in key order.
func MatchSigs(sigs []Sig, tool, text string) []string {
	var hit []string
	for _, s := range sigs {
		if !slices.Contains(hit, s.Group) && s.Tool.MatchString(tool) && s.In.MatchString(text) {
			hit = append(hit, s.Group)
		}
	}
	return hit
}

// ParseWords reads the prompt patterns (<situations><g>/words/<n>) out of notes, case-insensitive; bad as in ParseSigs.
func (s Shelves) ParseWords(kvs []store.KV) (words []Word, bad []string) {
	wordsKey := s.groupKey(`words/[^/]+`)
	for _, e := range kvs {
		m := wordsKey.FindStringSubmatch(e.Key)
		if m == nil {
			continue
		}
		rx, err := regexp.Compile(`(?i)` + e.Value)
		if err != nil || strings.TrimSpace(e.Value) == "" {
			bad = append(bad, e.Key)
			continue
		}
		words = append(words, Word{m[1], rx})
	}
	return words, bad
}

// MatchWords returns the groups with a pattern that fits the prompt, each once, in key order.
func MatchWords(words []Word, prompt string) []string {
	var hit []string
	for _, w := range words {
		if !slices.Contains(hit, w.Group) && w.RX.MatchString(prompt) {
			hit = append(hit, w.Group)
		}
	}
	return hit
}

// ToolText is what a signature is matched against: the command itself for Bash (so a newline is a newline and ^ a line
// start), the input's JSON for any other tool.
func ToolText(tool string, input json.RawMessage) string {
	if c := BashCommand(tool, input); c != "" {
		return c
	}
	return compact(input)
}

// BashCommand is a Bash call's command, "" for another tool, for none, or for an input that does not parse.
func BashCommand(tool string, input json.RawMessage) string {
	var v struct {
		Command string `json:"command"`
	}
	if tool != "Bash" || json.Unmarshal(input, &v) != nil {
		return ""
	}
	return v.Command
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

// Situation is the line of one recognised situation: its note (what | move) and the keys of the rules linked to it.
func (s Shelves) Situation(group, what string, linked []string) string {
	line := s.Sit() + group
	if what != "" {
		line += " " + what
	}
	if len(linked) > 0 {
		line += " | rules: " + strings.Join(linked, " ")
	}
	return line
}

// SituationCall is the block of the situations a tool call fits, one Situation line each, in the roles' own words.
func (s Shelves) SituationCall(lines []string) string {
	return s.Roles.Text("situation-call", map[string]string{"situations": strings.Join(lines, " || ")})
}

// Lib is a library a situation brings: its name and the prefix its lines are read under (ending in "/").
type Lib struct{ Name, Under string }

// Libs names the libraries among the linked keys, each once, in key order. With a legend (the library_legend role) a
// key <legend><n> brings <library><n>/ of every library shelf; without one a key <library><n> brings <library><n>/. A
// name is not empty and holds no "/". No library shelf (the default): no library.
func (s Shelves) Libs(linked []string) []Lib {
	libraries, legend := s.Roles.List("library"), s.Roles.Prefix("library_legend")
	var out []Lib
	add := func(l Lib) {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, k := range linked {
		if legend != "" {
			if n, ok := strings.CutPrefix(k, legend); ok && libName(n) {
				for _, l := range libraries {
					add(Lib{n, l + n + "/"})
				}
			}
			continue
		}
		for _, l := range libraries {
			if n, ok := strings.CutPrefix(k, l); ok && libName(n) {
				add(Lib{n, l + n + "/"})
			}
		}
	}
	return out
}

func libName(n string) bool { return n != "" && !strings.Contains(n, "/") }

// LibText is a library printed whole: every note under lib.Under, one line.
func (s Shelves) LibText(lib Lib, kvs []store.KV) string {
	parts := make([]string, len(kvs))
	for i, e := range kvs {
		parts[i] = e.Key + ": " + e.Value
	}
	return strings.TrimSuffix(lib.Under, "/") + " (loaded once this session): " + strings.Join(parts, " ;; ")
}

// Notes is the always-on lines: every value under <hooks>prompt/, in key order.
func (s Shelves) Notes(kvs []store.KV) string {
	var lines []string
	for _, e := range kvs {
		if strings.HasPrefix(e.Key, s.Prompt()) {
			lines = append(lines, e.Key+": "+e.Value)
		}
	}
	return strings.Join(lines, "\n")
}

// WantRecall says whether a prompt carries enough words to search the notes with.
func WantRecall(prompt string) bool { return len(strings.Fields(prompt)) >= MinWords }

// PickRecall keeps the hits worth printing: not under a recall_skip shelf and not the always-on notes (already
// printed), at or over MinScore, the first Top.
func (s Shelves) PickRecall(hits []search.KVHit) []search.KVHit {
	var out []search.KVHit
	for _, h := range hits {
		if s.Roles.HasPrefix("recall_skip", h.Key) || strings.HasPrefix(h.Key, s.Prompt()) || h.Score < MinScore {
			continue
		}
		if out = append(out, h); len(out) == Top {
			break
		}
	}
	return out
}

// Recall prints the picked hits, and under them a line naming the stale ones: a note that went old must be checked
// against the source, then rewritten or deleted.
func Recall(hits []search.KVHit) string {
	if len(hits) == 0 {
		return ""
	}
	lines := []string{"kv for your words (a hit is a pointer, not the state: check it before saying it):"}
	var stale []string
	for _, h := range hits {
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
	return strings.Join(lines, "\n")
}
