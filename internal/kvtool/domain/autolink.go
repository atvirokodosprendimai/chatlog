// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The rules that make an edge, named in the report and in the undo file.
const (
	RuleNamed   = "named"   // a value names an existing key (or starts with the superseded word)
	RuleWording = "wording" // supersedes X, replaces X, superseded by X
	RuleRepeats = "repeat"  // the keys a value saying the repeat word names are one class
	RuleChat    = "chat"    // chat:<id> is where it was decided
	RuleCommit  = "commit"  // <alias>@<sha>
	RuleFamily  = "family"  // the same stem with another suffix (the stem_suffix role)
	RuleFile    = "file"    // path.ext:N or path.ext:N-M
	RuleURL     = "url"     // http:// or https://
)

// The predicates the rules write (the third, supersedes, comes in as FindIn.SupersedesPred).
const (
	PredSeeAlso   = "see_also"
	PredDecidedBy = "decided_by"
)

const (
	repeatsMax = 6  // keys of one repeat-word value linked pairwise: 15 pairs at most
	familyMax  = 10 // a stem shared by more keys is a word, not a family
	shownMax   = 20 // edges a dry run of autolink prints without All
)

var (
	keyRefRE        = regexp.MustCompile(`\b[a-z]+(/[A-Za-z0-9._-]+)+`)
	chatRefRE       = regexp.MustCompile(`chat:[0-9]+`)
	supersedesRE    = regexp.MustCompile(`(?i)\b(?:supersedes|replaces)\s+(` + keyRefRE.String() + `)`)
	supersededByRE  = regexp.MustCompile(`(?i)\bsuperseded\s+by\s+(` + keyRefRE.String() + `)`)
	negationRE      = regexp.MustCompile(`(?i)\b(?:not|never|no longer|reverted|undone)\b`)
	clauseEndRE     = regexp.MustCompile(`[,;.(]`)
	urlRefRE        = regexp.MustCompile("https?://[^\\s<>\"'`\\[\\]{}|\\\\^]+")
	urlListRE       = regexp.MustCompile(`,https?://`)
	fileRefRE       = regexp.MustCompile(`[~A-Za-z0-9_./-]*[A-Za-z0-9_-]\.[A-Za-z][A-Za-z0-9]*:[0-9]+(?:-[0-9]+)?`)
	refTrailingCuts = ".,;:)"
)

// Pair is two ends of a link in key order: a pair is linked whatever the direction or the predicate.
type Pair [2]string

// PairIn is the two ends.
type PairIn struct{ A, B string }

// PairOut is the pair of the two ends.
type PairOut struct{ Pair Pair }

// NewPair is the pair of A and B, in key order.
func NewPair(in PairIn) PairOut { return PairOut{Pair: pairOf(in.A, in.B)} }

func pairOf(a, b string) Pair {
	if b < a {
		a, b = b, a
	}
	return Pair{a, b}
}

// Found is one edge Find makes and the rule that made it.
type Found struct {
	Link
	Rule string `json:"rule"`
}

// FindIn is the notes to read, the project aliases the store knows (alias@<sha> names a commit of that project) and the
// pairs already linked, which no rule links again; and what the roles and the store say: the never-linked prefixes, the
// stem suffix pattern (nil: no families), the repeat word ("" turns the rule off), the superseded word ("" turns it
// off), the global prefix, the supersedes predicate and the longest pointer in bytes (a longer one is skipped).
type FindIn struct {
	Notes          []Note
	Aliases        []string
	Linked         map[Pair]bool
	Never          []string
	Suffix         *regexp.Regexp
	RepeatWord     string
	SupersededWord string
	GlobalPrefix   string
	SupersedesPred string
	PointerMax     int
}

// FindOut is the new edges, in the order of the notes (families last), how many of each predicate and of each rule, and
// how many edges a rule found that were already linked.
type FindOut struct {
	Keys                           int
	Links                          []Found
	Supersedes, DecidedBy, SeeAlso int
	ByRule                         map[string]int
	Already                        int
}

// Find applies the rules of docs/kv-linkgen.md to each note: R1 named keys, R2 wording, R3 the repeat word, R4 chat:,
// R5 alias@sha, R6 families. An edge never points under Never, never to itself, never to a key not among the notes
// (pointers chat: and alias@sha aside), and one pair gets one edge: an already linked pair none, and of the edges a run
// makes for one pair the strongest (supersedes, decided_by, see_also; the first in note order among equals).
func Find(in FindIn) FindOut {
	notes := map[string]Note{}
	for _, n := range in.Notes {
		notes[n.Key] = n
	}
	out := FindOut{Keys: len(notes), ByRule: map[string]int{}}
	commitRE := commitRef(in.Aliases)
	repeatRE, superWord := repeatRef(in.RepeatWord), in.SupersededWord
	isKey := func(k string) bool { _, ok := notes[k]; return ok }
	var cands []Found
	add := func(s, p, o, rule string) {
		cands = append(cands, Found{Link: Link{S: s, P: p, O: o}, Rule: rule})
	}
	for _, n := range in.Notes {
		named, inText := namedKeys(n, in.GlobalPrefix, isKey)
		superseded := superWord != "" && (strings.HasPrefix(n.Value, superWord) || strings.HasPrefix(n.Value, strings.ToLower(superWord)))
		if superseded {
			for _, o := range named {
				add(o, in.SupersedesPred, n.Key, RuleNamed)
			}
		}
		for _, m := range wording(n.Value, supersedesRE) {
			if o := refKey(m, in.GlobalPrefix, isKey); o != "" {
				add(n.Key, in.SupersedesPred, o, RuleWording)
			}
		}
		for _, m := range wording(n.Value, supersededByRE) {
			if s := refKey(m, in.GlobalPrefix, isKey); s != "" {
				add(s, in.SupersedesPred, n.Key, RuleWording)
			}
		}
		for _, o := range sortedUnique(chatRefRE.FindAllString(n.Value, -1)) {
			add(n.Key, PredDecidedBy, o, RuleChat)
		}
		if !superseded {
			for _, o := range named {
				add(n.Key, PredSeeAlso, o, RuleNamed)
			}
		}
		if commitRE != nil {
			for _, o := range sortedUnique(commitRE.FindAllString(n.Value, -1)) {
				add(n.Key, PredSeeAlso, o, RuleCommit)
			}
		}
		files, urls := pointers(n.Value, in.PointerMax)
		for _, o := range files {
			add(n.Key, PredSeeAlso, o, RuleFile)
		}
		for _, o := range urls {
			add(n.Key, PredSeeAlso, o, RuleURL)
		}
		if repeatRE != nil && repeatRE.MatchString(n.Value) {
			class := inText[:min(repeatsMax, len(inText))]
			for i, a := range class {
				for _, b := range class[i+1:] {
					add(a, PredSeeAlso, b, RuleRepeats)
				}
			}
		}
	}
	for _, f := range families(in.Notes, in.Never, in.Suffix) {
		newest := f[len(f)-1]
		for _, m := range f[:len(f)-1] {
			add(m, PredSeeAlso, newest, RuleFamily)
		}
	}
	keep, already := pick(cands, in.Linked, in.Never)
	out.Already = already
	for i, c := range cands {
		if !keep[i] {
			continue
		}
		out.Links = append(out.Links, c)
		out.ByRule[c.Rule]++
		switch c.P {
		case in.SupersedesPred:
			out.Supersedes++
		case PredDecidedBy:
			out.DecidedBy++
		default:
			out.SeeAlso++
		}
	}
	return out
}

// predicateRank orders the predicates strongest first: supersedes (any other word too) 0, decided_by 1, see_also 2.
func predicateRank(p string) int {
	switch p {
	case PredDecidedBy:
		return 1
	case PredSeeAlso:
		return 2
	}
	return 0
}

// pick says which candidates are written: none under never or to itself, none for a pair already linked (each such
// pair counted once in already), and for each pair the strongest predicate, the first in candidate order among equals.
func pick(cands []Found, linked map[Pair]bool, never []string) (keep []bool, already int) {
	order := make([]int, len(cands))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return predicateRank(cands[a].P) - predicateRank(cands[b].P) })
	keep = make([]bool, len(cands))
	made := map[Pair]bool{}
	for _, i := range order {
		l := cands[i].Link
		if l.S == l.O || hasPrefix(l.O, never) {
			continue
		}
		p := pairOf(l.S, l.O)
		switch {
		case made[p]:
		case linked[p]:
			made[p] = true
			already++
		default:
			made[p] = true
			keep[i] = true
		}
	}
	return keep, already
}

// namedKeys returns the existing keys a note's value names, itself left out (global/X names the global key X): sorted,
// and once each in the order the value names them.
func namedKeys(n Note, globalPrefix string, isKey func(string) bool) (sorted, inText []string) {
	seen := map[string]bool{}
	for _, r := range keyRefRE.FindAllString(n.Value, -1) {
		if o := refKey(r, globalPrefix, isKey); o != "" && o != n.Key && !seen[o] {
			seen[o] = true
			inText = append(inText, o)
		}
	}
	return sortedUnique(slices.Clone(inText)), inText
}

// wording returns the reference each match of re in value captures, but not one whose clause (the text back to the last
// comma, semicolon, period or bracket) says not, never, no longer, reverted or undone before it.
func wording(value string, re *regexp.Regexp) []string {
	var refs []string
	for _, m := range re.FindAllStringSubmatchIndex(value, -1) {
		clause := value[:m[0]]
		if ends := clauseEndRE.FindAllStringIndex(clause, -1); len(ends) > 0 {
			clause = clause[ends[len(ends)-1][1]:]
		}
		if !negationRE.MatchString(clause) {
			refs = append(refs, value[m[2]:m[3]])
		}
	}
	return refs
}

// pointers returns the file lines (R7) and the URLs (R8) a value names, each once, in the order the value names them. A
// URL is cut at a space, quote or angle bracket, its trailing .,;:) dropped; the URLs are blanked out before files are
// read, so a path inside a URL stays the URL's. A file is path.ext:N or path.ext:N-M whose extension starts with a letter
// (an IP:port, a time, a version are none); after a colon it is part of another pointer (git:alias@sha:path:N, left to
// the commit rule) unless that colon ends `file:` (file:path:N names path:N). A pointer over pointerMax bytes is skipped.
func pointers(value string, pointerMax int) (files, urls []string) {
	seen := map[string]bool{}
	keep := func(list *[]string, p string) {
		if len(p) <= pointerMax && !seen[p] {
			seen[p] = true
			*list = append(*list, p)
		}
	}
	rest := []byte(value)
	for _, m := range urlRefRE.FindAllStringIndex(value, -1) {
		for _, u := range splitURLList(value[m[0]:m[1]]) { // a list written a,b with no space is several URLs
			if u = trimURL(u); strings.Contains(u, "://") && !strings.HasSuffix(u, "://") {
				keep(&urls, u)
			}
		}
		for i := m[0]; i < m[1]; i++ {
			rest[i] = ' '
		}
	}
	text := string(rest)
	for _, m := range fileRefRE.FindAllStringIndex(text, -1) {
		if m[0] > 0 {
			switch text[m[0]-1] {
			case '@', '\\': // a host of an address (bob@b.co:5), the tail of a Windows path: no file of ours
				continue
			case ':':
				if !strings.HasSuffix(text[:m[0]], "file:") {
					continue
				}
			}
		}
		keep(&files, text[m[0]:m[1]])
	}
	return files, urls
}

// trimURL cuts the punctuation a sentence puts after a URL (.,;:) and a closing bracket the URL did not open, so
// .../Foo_(bar) keeps its own and (see https://x.dev/a) drops the sentence's.
func trimURL(u string) string {
	for {
		switch {
		case strings.HasSuffix(u, ")") && strings.Count(u, ")") > strings.Count(u, "("):
			u = u[:len(u)-1]
		case len(u) > 0 && strings.ContainsRune(".,;:", rune(u[len(u)-1])):
			u = u[:len(u)-1]
		default:
			return u
		}
	}
}

// splitURLList cuts a run of URLs joined by commas (http://a,http://b) at each comma that starts another URL.
func splitURLList(s string) []string {
	var out []string
	start := 0
	for _, m := range urlListRE.FindAllStringIndex(s, -1) {
		out = append(out, s[start:m[0]])
		start = m[0] + 1
	}
	return append(out, s[start:])
}

// refKey is the key a reference in a value names, or "" when it names none: trailing punctuation cut, global/X read as X.
func refKey(r, globalPrefix string, isKey func(string) bool) string {
	r = strings.TrimRight(r, refTrailingCuts)
	if isKey(r) {
		return r
	}
	if g, ok := strings.CutPrefix(r, globalPrefix); ok && globalPrefix != "" && isKey(g) {
		return g
	}
	return ""
}

func sortedUnique(s []string) []string {
	slices.Sort(s)
	return slices.Compact(s)
}

// families groups the keys of one folder whose last segment is one stem with a suffix the stem_suffix role matches (or
// none), 2 to familyMax of them, folders under never left out; each family is sorted oldest first by the time of the
// last write, the key breaking ties. The families come sorted by their first key. With no suffix role a key is its
// own stem, so there are no families.
func families(notes []Note, never []string, suffix *regexp.Regexp) [][]string {
	by := map[string][]Note{}
	for _, n := range notes {
		if hasPrefix(n.Key, never) {
			continue
		}
		stem := stemOf(n.Key, suffix)
		by[stem] = append(by[stem], n)
	}
	var out [][]string
	for _, f := range by {
		if len(f) < 2 || len(f) > familyMax {
			continue
		}
		slices.SortFunc(f, func(a, b Note) int { return cmp.Or(a.Time.Compare(b.Time), strings.Compare(a.Key, b.Key)) })
		keys := make([]string, len(f))
		for i, n := range f {
			keys[i] = n.Key
		}
		out = append(out, keys)
	}
	slices.SortFunc(out, func(a, b []string) int { return strings.Compare(slices.Min(a), slices.Min(b)) })
	return out
}

// stemOf is a key without the last match of suffix when that match ends the key and what is left holds a "/" (a date
// or a time, say, as the stem_suffix role tells), else the key itself: the name a family shares.
func stemOf(key string, suffix *regexp.Regexp) string {
	if suffix == nil {
		return key
	}
	if ms := suffix.FindAllStringIndex(key, -1); len(ms) > 0 {
		if m := ms[len(ms)-1]; m[1] == len(key) && m[0] > 0 && strings.Contains(key[:m[0]], "/") {
			return key[:m[0]]
		}
	}
	return key
}

// repeatRef matches word as a whole word in any case; nil when there is none (the repeat rule is off).
func repeatRef(word string) *regexp.Regexp {
	if word == "" {
		return nil
	}
	return regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(word) + `\b`)
}

// commitRef matches alias@<7 to 40 hex digits> for the aliases given, the longest alias tried first; nil when there are none.
func commitRef(aliases []string) *regexp.Regexp {
	al := slices.DeleteFunc(slices.Clone(aliases), func(a string) bool { return a == "" }) // an empty alias would link a bare @sha
	if len(al) == 0 {
		return nil
	}
	slices.SortFunc(al, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	for i, a := range al {
		al[i] = regexp.QuoteMeta(a)
	}
	return regexp.MustCompile(`\b(` + strings.Join(al, "|") + `)@[0-9a-f]{7,40}`)
}

func hasPrefix(key string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// NeighboursOut is, for each key read, the keys and pointers its live edges reach, out and in: their number is its
// link count, and a key among them is already linked to it either way.
type NeighboursOut struct{ ByKey map[string][]string }

// Neighbours shapes one chunk of edges: an out-edge into another project's key names the key with @project (a link all
// the same, but not to this project's key of the name), an in-edge names its subject.
func Neighbours(in EdgesIn) NeighboursOut {
	out := map[string][]string{}
	for _, key := range in.Keys {
		for _, e := range in.Out[key] {
			o := e.O
			if e.OProject != "" {
				o += "@" + e.OProject
			}
			out[key] = append(out[key], o)
		}
		for _, e := range in.In[key] {
			out[key] = append(out[key], e.S)
		}
	}
	return NeighboursOut{ByKey: out}
}

// LinkedIn is the neighbours of each key, as Neighbours made them.
type LinkedIn struct{ ByKey map[string][]string }

// LinkedOut is every pair the neighbours make.
type LinkedOut struct{ Pairs map[Pair]bool }

// Linked is the pairs the neighbours make, whatever the direction.
func Linked(in LinkedIn) LinkedOut {
	linked := map[Pair]bool{}
	for k, os := range in.ByKey {
		for _, o := range os {
			linked[pairOf(k, o)] = true
		}
	}
	return LinkedOut{Pairs: linked}
}

// ReportIn is what Find found and how it is shown: Dry lists the first 20 edges (All: every edge) after the counts.
type ReportIn struct {
	Found    FindOut
	Dry, All bool
}

// ReportOut is the text an autolink run prints before it writes: the counts, one line per rule and, dry, the edges.
type ReportOut struct{ Text string }

// Report shapes the report of a run: "keys N, edges found M (...), already linked K", a line per rule, and, when Dry,
// the edges as tab-separated s, p, o, rule.
func Report(in ReportIn) ReportOut {
	var b strings.Builder
	f := in.Found
	fmt.Fprintf(&b, "keys %d, edges found %d (supersedes %d, decided_by %d, see_also %d), already linked %d\n",
		f.Keys, len(f.Links), f.Supersedes, f.DecidedBy, f.SeeAlso, f.Already)
	for _, r := range []string{RuleNamed, RuleWording, RuleRepeats, RuleChat, RuleCommit, RuleFamily, RuleFile, RuleURL} {
		fmt.Fprintf(&b, "rule %s: %d\n", r, f.ByRule[r])
	}
	if in.Dry {
		shown := f.Links
		if !in.All {
			shown = shown[:min(shownMax, len(shown))]
		}
		for _, l := range shown {
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s\n", l.S, l.P, l.O, l.Rule)
		}
	}
	return ReportOut{Text: b.String()}
}
