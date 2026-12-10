// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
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

// Found is a note a rag's search found: its key and its score from 0 to 1 (a cosine, or WordScore).
type Found struct {
	Key   string
	Score float64
}

// Pick is the keys a rag says: under one of the prefixes (a global/ key read bare; none: every key), at or over
// minscore, each key once at its largest score, best first, ties by key, at most MaxRag.
func Pick(found []Found, prefixes []string, minscore float64) []string {
	best := map[string]float64{}
	for _, f := range found {
		if !(f.Score >= minscore) || !under(f.Key, prefixes) {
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

// under says whether a key is under one of the prefixes; with none, every key but the hook notes and the counters (a
// note's own miss text or a counter is no memory).
func under(key string, prefixes []string) bool {
	bare := strings.TrimPrefix(key, store.GlobalPrefix)
	if len(prefixes) == 0 {
		return !strings.HasPrefix(bare, "hook/") && !strings.HasPrefix(bare, "counter/")
	}
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(bare, p) })
}

// WordScore is how much of a query a note found by words holds: the query's distinct terms (store.Terms, lower-cased)
// that the note's key and head hold, over their number but at least MinTerms, from 0 to 1; 0 for a query with no term.
// bm25 is not used: it compares the notes of one answer only, and a minscore needs one scale.
func WordScore(query, key, head string) float64 {
	terms := store.Terms(strings.ToLower(query))
	if len(terms) == 0 {
		return 0
	}
	has := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(key+" "+head), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '_' }) {
		has[w] = true
	}
	held := 0
	for _, t := range terms {
		if has[t] {
			held++
		}
	}
	return float64(held) / float64(max(len(terms), MinTerms))
}

// MinTerms is the fewest terms a word score is over: `Killed` or `permission denied` alone is no cause, and a note that
// holds those words would else score 1.0.
const MinTerms = 4
