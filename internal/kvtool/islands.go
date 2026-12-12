// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// PredAppliesTo is the predicate kv islands proposes: the note is about that island.
const PredAppliesTo = "applies_to"

// islandCommon is the node every island shares: a head never names it by words.
const islandCommon = "common"

// NoBare, as a word of an island's line in a words file, turns off the island's own name as a word: for a name that is
// also an ordinary word, which only the line's other words then stand for.
const NoBare = "-"

// IslandWords are the extra words a head names an island by, from a words file (ParseIslandWords): island name -> its
// words. A word ending in * is a stem (any word starting with it); a word starting with = keeps its case; NoBare turns
// the island's own name off. The code knows no island: without a file a head names an island by its node name only.
type IslandWords struct {
	Words map[string][]string
}

// islandName is an island name as a words file may write it: the part of an island/<name> node after island/.
var islandName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// ParseIslandWords reads a words file: one line per island, `island<TAB>word word ...`; a blank line and a line starting
// with # are skipped. A line with no tab, no island, no word, an island that is no single name, an island named twice,
// or a word that is only = or *, or holds * before its end, is refused with its line number.
func ParseIslandWords(r io.Reader) (IslandWords, error) {
	out := IslandWords{Words: map[string][]string{}}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		island, rest, ok := strings.Cut(line, "\t")
		words := strings.Fields(rest)
		switch {
		case !ok:
			return IslandWords{}, fmt.Errorf("line %d: no tab: a line is island<TAB>word word ...", n)
		case !islandName.MatchString(island):
			return IslandWords{}, fmt.Errorf("line %d: %q is no island name (the part after island/, no slash)", n, island)
		case len(words) == 0:
			return IslandWords{}, fmt.Errorf("line %d: island %s has no word", n, island)
		case out.Words[island] != nil:
			return IslandWords{}, fmt.Errorf("line %d: island %s is named twice", n, island)
		}
		for _, w := range words {
			body := strings.TrimSuffix(strings.TrimPrefix(w, "="), "*")
			if w != NoBare && (body == "" || strings.Contains(body, "*")) {
				return IslandWords{}, fmt.Errorf("line %d: word %q: =Word keeps case, word* is a stem, - turns the name off", n, w)
			}
		}
		out.Words[island] = words
	}
	if err := sc.Err(); err != nil {
		return IslandWords{}, err
	}
	return out, nil
}

// islandMatcher is one island's compiled words: a head it matches names island.
type islandMatcher struct {
	re     *regexp.Regexp
	island string
}

// wordsRE matches any of words on word boundaries (a stem word* only on the left), case-insensitively except a word
// written =Word, which matches with its case.
func wordsRE(words []string) *regexp.Regexp {
	alts := make([]string, 0, len(words))
	for _, w := range words {
		exact := strings.HasPrefix(w, "=")
		w = strings.TrimPrefix(w, "=")
		alt := regexp.QuoteMeta(w)
		if stem, ok := strings.CutSuffix(w, "*"); ok {
			alt = regexp.QuoteMeta(stem) + `\w*`
		}
		if exact {
			alt = `(?-i:` + alt + `)`
		}
		alts = append(alts, alt)
	}
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(alts, "|") + `)\b`)
}

// IslandLinksIn is the notes as kv_read returns them (key, value, project, out edges) and the extra words of a words
// file (none: node names only).
type IslandLinksIn struct {
	Notes []store.KV
	Words IslandWords
}

// IslandMatch is a note whose head names more than one island, and those islands.
type IslandMatch struct {
	Key     string
	Islands []string
}

// IslandLinksOut is the proposed edges sorted by subject, the island names the input holds, and what became of each
// note: Skipped not a candidate (no global lesson/ or known/ note, or a counter; the island nodes not counted), Linked
// already applies to an island, Ambiguous names two or more, None names none; PerIsland the edges per island.
type IslandLinksOut struct {
	Notes, Candidates, Skipped, Linked, None int
	Islands                                  []string
	Links                                    []store.Link
	PerIsland                                map[string]int
	Ambiguous                                []IslandMatch
}

// IslandLinks proposes (note applies_to island/<name>) for each global lesson/ or known/ note with no island edge whose
// head names exactly one island of the input. Pure: it reads only in and writes nothing.
func IslandLinks(in IslandLinksIn) IslandLinksOut {
	out := IslandLinksOut{Notes: len(in.Notes), PerIsland: map[string]int{}}
	set := map[string]bool{}
	for _, n := range in.Notes {
		// a node is a live global note: a project's island/x key or a deleted node names no island
		global := n.Project == store.GlobalProject || strings.HasPrefix(n.Key, store.GlobalPrefix)
		if name, ok := strings.CutPrefix(strings.TrimPrefix(n.Key, store.GlobalPrefix), knowpush.IslandNode); ok && global && n.DeletedAt == nil && name != "" && !strings.Contains(name, "/") {
			set[name] = true
		}
	}
	out.Islands = slices.Sorted(maps.Keys(set))
	// one matcher per island, built here once: its own name (unless the words file turns it off) and its file words
	var matchers []islandMatcher
	for _, name := range out.Islands {
		out.PerIsland[name] = 0
		if name == islandCommon {
			continue
		}
		var words []string
		extra := in.Words.Words[name]
		if !slices.Contains(extra, NoBare) {
			words = append(words, name)
		}
		for _, w := range extra {
			if w != NoBare {
				words = append(words, w)
			}
		}
		if len(words) > 0 {
			matchers = append(matchers, islandMatcher{wordsRE(words), name})
		}
	}
	notes := slices.Clone(in.Notes)
	// by the bare key: a note read as global/lesson/x sorts where lesson/x does, so the plan is in subject order
	slices.SortStableFunc(notes, func(a, b store.KV) int {
		return strings.Compare(strings.TrimPrefix(a.Key, store.GlobalPrefix), strings.TrimPrefix(b.Key, store.GlobalPrefix))
	})
	for _, n := range notes {
		key := strings.TrimPrefix(n.Key, store.GlobalPrefix)
		if strings.HasPrefix(key, knowpush.IslandNode) {
			continue
		}
		global := n.Project == store.GlobalProject || key != n.Key
		if !global || !(strings.HasPrefix(key, "lesson/") || strings.HasPrefix(key, "known/")) || knowpush.Counter(key) {
			out.Skipped++
			continue
		}
		out.Candidates++
		if len(knowpush.Islands(n.Out)) > 0 {
			out.Linked++
			continue
		}
		var named []string
		for _, m := range matchers {
			if m.re.MatchString(n.Value) {
				named = append(named, m.island)
			}
		}
		switch len(named) {
		case 0:
			out.None++
		case 1:
			// the subject spelled global/<key>: kv_link files an edge in the caller's project otherwise, where the wake
			// filter and the channel, which read the global note's edges, never see it
			out.Links = append(out.Links, store.Link{S: store.GlobalPrefix + key, P: PredAppliesTo, O: knowpush.IslandNode + named[0], By: store.ByMe})
			out.PerIsland[named[0]]++
		default:
			out.Ambiguous = append(out.Ambiguous, IslandMatch{Key: n.Key, Islands: named})
		}
	}
	return out
}

// IslandPlanIn is one plan run: the kv_read answer to read (a JSON array of notes), the words file parsed (none: node
// names only), and where the plan and its summary go.
type IslandPlanIn struct {
	Notes        io.Reader
	Words        IslandWords
	Out, Summary io.Writer
}

// IslandPlan reads the notes, writes the kv_link plan IslandLinks proposes to Out (one JSON line per edge, sorted by
// subject) and its summary to Summary. It writes to no store.
func IslandPlan(in IslandPlanIn) (IslandLinksOut, error) {
	var notes []store.KV
	if err := json.NewDecoder(in.Notes).Decode(&notes); err != nil {
		return IslandLinksOut{}, fmt.Errorf("not a kv_read answer (a JSON array of notes): %w", err)
	}
	res := IslandLinks(IslandLinksIn{Notes: notes, Words: in.Words})
	var b strings.Builder
	for _, l := range res.Links {
		line, err := json.Marshal(l)
		if err != nil {
			return res, err
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if _, err := io.WriteString(in.Out, b.String()); err != nil {
		return res, err
	}
	b.Reset()
	fmt.Fprintf(&b, "notes %d, islands %d, skipped %d, candidates %d\n", res.Notes, len(res.Islands), res.Skipped, res.Candidates)
	fmt.Fprintf(&b, "already linked %d, edges %d, ambiguous %d, none %d\n", res.Linked, len(res.Links), len(res.Ambiguous), res.None)
	for _, name := range res.Islands {
		fmt.Fprintf(&b, "%s%s %d\n", knowpush.IslandNode, name, res.PerIsland[name])
	}
	for _, a := range res.Ambiguous {
		fmt.Fprintf(&b, "ambiguous %s: %s\n", a.Key, strings.Join(a.Islands, " "))
	}
	_, err := io.WriteString(in.Summary, b.String())
	return res, err
}
