// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package stopkind judges the blocks of a turn's last answer by their kind (problem:, solution:, neutral:) against the
// turn's kv calls and the known solutions of each problem key. It is pure: the steps are in stopkind_words.md.
package stopkind

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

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
	if strings.TrimSpace(in.Answer) == "" {
		return SplitOut{}
	}
	lead := in.Lead
	if lead == nil {
		lead = DefaultLead
	}
	var leadLines []string
	var heads []Block
	var bodies [][]string
	lines := strings.Split(in.Answer, "\n")
	hidden := fencedLines(lines)
	for i, line := range lines {
		if !hidden[i] {
			if kind, rest, ok := kindLine(line); ok {
				b := Block{Kind: kind}
				if kind != Neutral {
					b.Key = keyOf(rest)
				}
				heads = append(heads, b)
				bodies = append(bodies, []string{line})
				continue
			}
		}
		if len(heads) == 0 {
			leadLines = append(leadLines, line)
		} else {
			bodies[len(bodies)-1] = append(bodies[len(bodies)-1], line)
		}
	}
	var blocks []Block
	if leadIsBlock(leadLines, lead) {
		blocks = append(blocks, Block{N: 1, Text: strings.Join(leadLines, "\n")})
	}
	for i, b := range heads {
		b.N = len(blocks) + 1
		b.Text = strings.Join(bodies[i], "\n")
		blocks = append(blocks, b)
	}
	return SplitOut{Blocks: blocks}
}

// fencedLines marks the lines of every closed fenced code block, fence lines included. Fence lines pair up in order
// (first with second, third with fourth); a last fence line with no partner opens nothing and marks nothing.
func fencedLines(lines []string) []bool {
	hidden := make([]bool, len(lines))
	open := -1
	for i, l := range lines {
		if !isFence(l) {
			continue
		}
		if open < 0 {
			open = i
			continue
		}
		for j := open; j <= i; j++ {
			hidden[j] = true
		}
		open = -1
	}
	return hidden
}

// isFence says whether a line is a fence line: its trimmed text starts with three backticks and holds no other three
// backticks after them (a line that opens and closes a fence on itself is a plain line).
func isFence(l string) bool {
	t := strings.TrimSpace(l)
	return strings.HasPrefix(t, "```") && !strings.Contains(t[3:], "```")
}

// kindLine reads a kind line: its kind and the text after the colon.
func kindLine(line string) (kind, rest string, ok bool) {
	t := strings.TrimSpace(line)
	t = cutMark(t)
	t = strings.TrimPrefix(t, "**")
	for _, k := range []string{Problem, Solution, Neutral} {
		if len(t) < len(k) || !strings.EqualFold(t[:len(k)], k) {
			continue
		}
		r := strings.TrimPrefix(t[len(k):], "**")
		if !strings.HasPrefix(r, ":") {
			continue
		}
		return k, strings.TrimPrefix(r[1:], "**"), true
	}
	return "", "", false
}

// cutMark cuts one leading list, quote or heading mark: `- `, `* `, `+ `, `> `, a number with `.` or `)` and a space, or
// one to six `#` and a space; the rest is trimmed. A line with no such mark is returned as it is.
func cutMark(t string) string {
	if len(t) >= 2 && strings.IndexByte("-*+>", t[0]) >= 0 && t[1] == ' ' {
		return strings.TrimSpace(t[2:])
	}
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(t) && (t[i] == '.' || t[i] == ')') && t[i+1] == ' ' {
		return strings.TrimSpace(t[i+2:])
	}
	h := 0
	for h < len(t) && t[h] == '#' {
		h++
	}
	if h >= 1 && h <= 6 && h < len(t) && t[h] == ' ' {
		return strings.TrimSpace(t[h+1:])
	}
	return t
}

// keyOf is the key of a problem or solution line: its first word, cleaned, with a slash; else "".
func keyOf(rest string) string {
	f := strings.Fields(rest)
	if len(f) == 0 {
		return ""
	}
	w := strings.TrimRight(strings.TrimLeft(f[0], "`*\"'([{"), "`*\"'([{)]}.,;:")
	if !strings.Contains(w, "/") {
		return ""
	}
	return Norm(w)
}

// leadIsBlock says whether the lines before the first kind line make a block of kind "".
func leadIsBlock(lines, lead []string) bool {
	for _, l := range lines {
		t := strings.ToLower(strings.TrimSpace(l))
		if t == "" {
			continue
		}
		allowed := false
		for _, p := range lead {
			if p == "" {
				continue
			}
			if strings.HasPrefix(t, strings.ToLower(p)) {
				allowed = true
				break
			}
		}
		if !allowed {
			return true
		}
	}
	return false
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
	var finds []string
	in.Solutions = normSols(in.Solutions)
	for _, b := range Split(SplitIn{Answer: in.Answer, Lead: in.Lead}).Blocks {
		n := strconv.Itoa(b.N)
		switch b.Kind {
		case "":
			finds = append(finds, "block "+n+": no kind (problem:, solution: or neutral:)")
		case Problem:
			finds = append(finds, judgeProblem(in, b, n)...)
		case Solution:
			finds = append(finds, judgeSolution(in, b, n)...)
		}
	}
	if len(finds) == 0 {
		return Out{}
	}
	return Out{Block: true, Reason: "answer blocks: " + strings.Join(finds, "\n"), Count: len(finds)}
}

// normSols is the solutions keyed by Norm(key): the lists of keys that read as one are joined, in key order. The
// input map and its lists are not changed.
func normSols(m map[string][]Sol) map[string][]Sol {
	out := make(map[string][]Sol, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		nk := Norm(k)
		out[nk] = append(out[nk], m[k]...)
	}
	return out
}

func judgeProblem(in In, b Block, n string) []string {
	if b.Key == "" {
		return []string{"block " + n + " problem: no key"}
	}
	if sols := in.Solutions[b.Key]; len(sols) > 0 {
		lines := []string{"block " + n + " problem: " + b.Key + " has known solutions, answer with them:"}
		for i, s := range Rank(sols) {
			if i == MaxSolutions {
				break
			}
			line := "  - " + s.Key
			if h := firstLine(s.Head, SolHead); h != "" {
				line += ": " + h
			}
			lines = append(lines, line)
		}
		return []string{strings.Join(lines, "\n")}
	}
	for _, c := range in.Calls {
		for _, k := range slices.Concat(c.Read, c.Wrote) {
			if Norm(k) == b.Key {
				return nil
			}
		}
	}
	return []string{"block " + n + " problem: " + b.Key + " was neither kv_read nor kv_written in this turn"}
}

func judgeSolution(in In, b Block, n string) []string {
	if b.Key == "" {
		return []string{"block " + n + " solution: no key"}
	}
	var finds []string
	linked := false
	for _, c := range in.Calls {
		for _, l := range c.Links {
			if (l.P == "solved_by" || l.P == "fixed_by") && (Norm(l.S) == b.Key || Norm(l.O) == b.Key) {
				linked = true
			}
		}
	}
	if !linked {
		finds = append(finds, "block "+n+" solution: no kv_link solved_by for "+b.Key+" in this turn")
	}
	if !Evidence(proofText(b.Text)) {
		finds = append(finds, "block "+n+" solution: no proven_by (a sha, rc=, exit, n/m, run or #N) in the block")
	}
	return finds
}

// proofText is a solution block's text with its kind word and its key cut from the first line: what a proof is looked
// for in (a key that looks like a sha is not its own proof).
func proofText(text string) string {
	first, tail, more := strings.Cut(text, "\n")
	_, rest, _ := kindLine(first)
	if f := strings.Fields(rest); len(f) > 0 {
		rest = rest[strings.Index(rest, f[0])+len(f[0]):]
	}
	if more {
		return rest + "\n" + tail
	}
	return rest
}

// firstLine is the first line of s, trimmed, cut to n bytes, backed up to a rune start.
func firstLine(s string, n int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return s
}

// Norm is a key as the kind check compares it: global/ and an @label cut (stopkind_words.md, "Norm").
func Norm(key string) string {
	key = strings.TrimPrefix(key, "global/")
	if i := strings.LastIndex(key, "@"); i >= 0 && i > strings.LastIndex(key, "/") {
		key = key[:i]
	}
	return key
}

// Evidence says whether a text holds a proof: a sha, an rc or exit line, a count, a run or #number.
func Evidence(text string) bool {
	if proofRe.MatchString(text) {
		return true
	}
	for _, w := range shaRe.FindAllString(text, -1) {
		digit, letter := false, false
		for _, r := range w {
			if r >= '0' && r <= '9' {
				digit = true
			} else {
				letter = true
			}
		}
		if digit && letter {
			return true
		}
	}
	return false
}

var (
	shaRe   = regexp.MustCompile(`(?i)\b[0-9a-f]{7,40}\b`)
	proofRe = regexp.MustCompile(`(?i)\brc[= ]\d|\bexit (code )?\d|\b\d+(/\d+)? (passed|failed|ok|green|red|tests|rows|cases|killed)\b|\brun #?\d|#\d`)
)

// Rank is the solutions in the order a reason gives them (stopkind_words.md, "Rank"), a sorted copy.
func Rank(sols []Sol) []Sol {
	out := slices.Clone(sols)
	slices.SortStableFunc(out, func(a, b Sol) int {
		pa, pb := Evidence(a.Head), Evidence(b.Head)
		if pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		if pa {
			if c := cmp.Compare(b.Time, a.Time); c != 0 {
				return c
			}
		}
		if c := cmp.Compare(b.Links, a.Links); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Time, a.Time); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})
	return out
}
