// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DefaultMinScore is the least score a rag says a key with unless its note sets minscore: very high, so that a key that
// is not about the error is never said. Measured 2026-12-10 on the live kv (hookon_words.md, the table): the largest
// false hit scored 0.670, true hits 0.611 to 0.874.
const DefaultMinScore = 0.70

// MaxQuery bounds the text a rag searches with, in bytes.
const MaxQuery = 2000

// MaxRag is the most keys one rag says.
const MaxRag = 3

// MaxSimilar bounds the text Similar reads, for the key and the query, in bytes.
const MaxSimilar = 64 << 10

// Clip returns s within n bytes, on a rune boundary. It is the rule of tei.Clip, kept here because the domain imports no
// sibling; a test of the shell holds the two together.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// Score32 is a cosine as the float64 a minscore is compared with: the float32's shortest decimal, so a cosine 0.7 is 0.7
// and not 0.69999998 (widened as is it would miss a minscore of 0.70).
func Score32(s float32) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(s), 'g', -1, 32), 64)
	return f
}

var (
	tmpRX   = regexp.MustCompile(`\btmp\.[A-Za-z0-9]{6,}`)                             // a mktemp name
	absRX   = regexp.MustCompile(`(^|[\s'"(=])(?:~|\.\.?)?/(?:[\w.@+-]+/)*`)           // the directories of a path from /, ./, ../, ~/
	relRX   = regexp.MustCompile(`(^|[\s'"(=])(?:[\w.@+-]+/)+([\w@+-]+\.[A-Za-z]\w*)`) // dirs/ then a file with an extension
	lineRX  = regexp.MustCompile(`(\w)(?::\d+)+`)                                      // :line and :line:column after a word
	durRX   = regexp.MustCompile(`\b(?:\d+(?:\.\d+)?(?:ns|us|µs|ms|h|m|s))+\b`)        // a duration as Go prints it
	hex0xRX = regexp.MustCompile(`\b0[xX][0-9a-fA-F]+\b`)                              // a hex number written with 0x: always a value
	hexRX   = regexp.MustCompile(`\b[0-9a-fA-F]{4,}\b`)                                // a bare hex word: an id with a digit, or of 8 or more letters
	digitRX = regexp.MustCompile(`\d+(?:\.\d+)*`)                                      // any other number
)

// Similar is a text with what changes between two runs of one cause taken out (hookon_words.md, the order): mktemp
// names, the directories of paths, line and column numbers, durations, hex ids, other numbers; whitespace made one.
func Similar(s string) string {
	s = tmpRX.ReplaceAllString(s, "tmp")
	s = absRX.ReplaceAllString(s, "${1}")
	s = relRX.ReplaceAllString(s, "${1}${2}")
	s = lineRX.ReplaceAllString(s, "$1")
	s = durRX.ReplaceAllString(s, "")
	s = hex0xRX.ReplaceAllString(s, "")
	s = hexRX.ReplaceAllStringFunc(s, func(w string) string {
		if strings.ContainsAny(w, "0123456789") || len(w) >= 8 {
			return ""
		}
		return w
	})
	s = digitRX.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

// Found is a note a rag's search found: its key, its score from 0 to 1 (a cosine, or a word score), and its value (the
// head a deny rag names it with).
type Found struct {
	Key   string
	Score float64
	Head  string
}

// toolHead bounds each head a deny rag names a key with, in bytes.
const toolHead = 200

// toolList is how a deny rag names the keys it found: "<key>: <head>" each (the head's first line cut to toolHead; a key
// with no head alone), joined by " | ", in the keys' order. A key's head is the first one found for it.
func toolList(found []Found, keys []string) string {
	heads := map[string]string{}
	for _, f := range found {
		if _, ok := heads[f.Key]; !ok || heads[f.Key] == "" {
			heads[f.Key] = f.Head
		}
	}
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k
		head, _, _ := strings.Cut(heads[k], "\n")
		if head = strings.TrimSpace(head); head != "" {
			parts[i] += ": " + Clip(head, toolHead)
		}
	}
	return strings.Join(parts, " | ")
}

// Solution is a problem's solution a rag says (internal/hook/ragsolved_words.md): the name its solved_by (or fixed_by)
// edge gives, key@<label> when the edge names another project, and its note's head, "" for a name with no note (a
// pointer: chat:<id>, repo@sha, file:line).
type Solution struct {
	Key, Head string
}

// MaxSolved is the most solutions a rag says of one problem; SolvedHead bounds a solution's head on its line, in bytes.
const (
	MaxSolved  = 3
	SolvedHead = 200
)

// SolvedLine is how a rag says a problem's solution: "SOLVED: <problem> -> <solution>: <head>", the head's first line cut
// to SolvedHead; a solution with no head ends at its name.
func SolvedLine(problem string, s Solution) string {
	line := "SOLVED: " + problem + " -> " + s.Key
	head, _, _ := strings.Cut(s.Head, "\n")
	if head = strings.TrimSpace(head); head != "" {
		line += ": " + Clip(head, SolvedHead)
	}
	return line
}

// PickIn is what a rag found, the prefixes its note names (none: every shelf), its minscore, the hook notes' shelf
// (the roles' "hooks" prefix, whose keys are no memory) and the prefix of a global key.
type PickIn struct {
	Found    []Found
	Prefixes []string
	MinScore float64
	Hooks    string
	Global   string
}

// Pick is the keys a rag says: under one of the prefixes (a global/ key read bare; none: every key but the hook notes
// and the counters), at or over minscore, each key once at its largest score, best first, ties by key, at most MaxRag.
func Pick(in PickIn) []string {
	best := map[string]float64{}
	for _, f := range in.Found {
		if !(f.Score >= in.MinScore) || !under(f.Key, in) {
			continue
		}
		if s, ok := best[f.Key]; !ok || f.Score > s {
			best[f.Key] = f.Score
		}
	}
	var keys []string
	for k := range best {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		switch {
		case best[a] > best[b]:
			return -1
		case best[a] < best[b]:
			return 1
		}
		return strings.Compare(a, b)
	})
	return keys[:min(len(keys), MaxRag)]
}

// under says whether a key is under one of the prefixes; with none, every key but the hook notes (under Hooks) and the
// counters (a note's own miss text or a counter is no memory).
func under(key string, in PickIn) bool {
	bare := strings.TrimPrefix(key, in.Global)
	if len(in.Prefixes) == 0 {
		return !strings.HasPrefix(bare, in.Hooks) && !strings.HasPrefix(bare, "counter/")
	}
	return slices.ContainsFunc(in.Prefixes, func(p string) bool { return strings.HasPrefix(bare, p) })
}
