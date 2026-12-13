// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package kvtool keeps the notes in order: autolink turns the references written inside values into links, sweep
// soft-deletes the notes gone stale.
package kvtool

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// AutolinkPrefixes are the notes autolink reads when none are named: the autolink role (none by default, so a run
// with no prefix named links nothing).
func AutolinkPrefixes(r system.Roles) []string { return r.List("autolink") }

// NeverLinked are the notes no generated edge points to, whose keys are never grouped into a family and which --similar
// never picks as a neighbour: the link_never role (none by default). Notes that go old are its use: a link outlives them.
func NeverLinked(r system.Roles) []string { return r.List("link_never") }

// LinkBatch is how many edges --similar puts into one KVLink call: one bad edge refuses its whole batch, and only that one.
// Autolink writes all its edges in one call, one transaction.
const LinkBatch = 200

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

// Who stated the edges this package writes (store.KVBy): autolink reads them from pointers in values, --similar only
// guesses them by meaning, so its edges are the tool's own claim.
const (
	SourceBy  = store.BySource
	SimilarBy = store.ByMe
)

// The predicates the rules write (store.KVSupersedes is the third).
const (
	PredSeeAlso   = "see_also"
	PredDecidedBy = "decided_by"
)

const (
	repeatsMax = 6  // keys of one repeat-word value linked pairwise: 15 pairs at most
	familyMax  = 10 // a stem shared by more keys is a word, not a family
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
	predicateRank   = map[string]int{store.KVSupersedes: 0, PredDecidedBy: 1, PredSeeAlso: 2}
	refTrailingCuts = ".,;:)"
)

// pointerMax is the longest object the store takes (a longer one would refuse the whole write): such a pointer is skipped.
const pointerMax = store.KVObjectMax

// Pair is two ends of a link in key order: a pair is linked whatever the direction or the predicate.
type Pair [2]string

// PairOf is the pair of a and b.
func PairOf(a, b string) Pair {
	if b < a {
		a, b = b, a
	}
	return Pair{a, b}
}

// Found is one edge Find makes and the rule that made it.
type Found struct {
	store.Link
	Rule string `json:"rule"`
}

// FindIn is the notes to read, the project aliases the store knows (alias@<sha> names a commit of that project) and the
// pairs already linked, which no rule links again.
type FindIn struct {
	Notes   []store.KV
	Aliases []string
	Linked  map[Pair]bool
	Roles   system.Roles // the repeat word, the never-linked prefixes, the stem suffix, the superseded word; zero = defaults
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
// R5 alias@sha, R6 families. An edge never points under NeverLinked, never to itself, never to a key not among the notes
// (pointers chat: and alias@sha aside), and one pair gets one edge: an already linked pair none, and of the edges a run
// makes for one pair the strongest (supersedes, decided_by, see_also; the first in note order among equals).
func Find(in FindIn) FindOut {
	notes := map[string]store.KV{}
	for _, n := range in.Notes {
		notes[n.Key] = n
	}
	out := FindOut{Keys: len(notes), ByRule: map[string]int{}}
	commitRE := commitRef(in.Aliases)
	never, suffix := NeverLinked(in.Roles), in.Roles.Pattern("stem_suffix")
	repeatRE, superWord := repeatRef(in.Roles.Word("repeat_word")), in.Roles.Word("superseded_word")
	isKey := func(k string) bool { _, ok := notes[k]; return ok }
	var cands []Found
	add := func(s, p, o, rule string) {
		cands = append(cands, Found{Link: store.Link{S: s, P: p, O: o}, Rule: rule})
	}
	for _, n := range in.Notes {
		named, inText := namedKeys(n, isKey)
		superseded := superWord != "" && (strings.HasPrefix(n.Value, superWord) || strings.HasPrefix(n.Value, strings.ToLower(superWord)))
		if superseded {
			for _, o := range named {
				add(o, store.KVSupersedes, n.Key, RuleNamed)
			}
		}
		for _, m := range wording(n.Value, supersedesRE) {
			if o := refKey(m, isKey); o != "" {
				add(n.Key, store.KVSupersedes, o, RuleWording)
			}
		}
		for _, m := range wording(n.Value, supersededByRE) {
			if s := refKey(m, isKey); s != "" {
				add(s, store.KVSupersedes, n.Key, RuleWording)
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
		files, urls := pointers(n.Value)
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
	for _, f := range families(in.Notes, never, suffix) {
		newest := f[len(f)-1]
		for _, m := range f[:len(f)-1] {
			add(m, PredSeeAlso, newest, RuleFamily)
		}
	}
	keep := pick(cands, in.Linked, never, &out.Already)
	for i, c := range cands {
		if !keep[i] {
			continue
		}
		out.Links = append(out.Links, c)
		out.ByRule[c.Rule]++
		switch c.P {
		case store.KVSupersedes:
			out.Supersedes++
		case PredDecidedBy:
			out.DecidedBy++
		default:
			out.SeeAlso++
		}
	}
	return out
}

// pick says which candidates are written: none under never or to itself, none for a pair already linked (each such
// pair counted once in already), and for each pair the strongest predicate, the first in candidate order among equals.
func pick(cands []Found, linked map[Pair]bool, never []string, already *int) []bool {
	order := make([]int, len(cands))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return predicateRank[cands[a].P] - predicateRank[cands[b].P] })
	keep := make([]bool, len(cands))
	made := map[Pair]bool{}
	for _, i := range order {
		l := cands[i].Link
		if l.S == l.O || hasPrefix(l.O, never) {
			continue
		}
		p := PairOf(l.S, l.O)
		switch {
		case made[p]:
		case linked[p]:
			made[p] = true
			*already++
		default:
			made[p] = true
			keep[i] = true
		}
	}
	return keep
}

// namedKeys returns the existing keys a note's value names, itself left out (global/X names the global key X): sorted,
// and once each in the order the value names them.
func namedKeys(n store.KV, isKey func(string) bool) (sorted, inText []string) {
	seen := map[string]bool{}
	for _, r := range keyRefRE.FindAllString(n.Value, -1) {
		if o := refKey(r, isKey); o != "" && o != n.Key && !seen[o] {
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
func pointers(value string) (files, urls []string) {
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
func refKey(r string, isKey func(string) bool) string {
	r = strings.TrimRight(r, refTrailingCuts)
	if isKey(r) {
		return r
	}
	if g, ok := strings.CutPrefix(r, store.GlobalPrefix); ok && isKey(g) {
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
func families(notes []store.KV, never []string, suffix *regexp.Regexp) [][]string {
	by := map[string][]store.KV{}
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
		slices.SortFunc(f, func(a, b store.KV) int { return cmp.Or(a.Time.Compare(b.Time), strings.Compare(a.Key, b.Key)) })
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

// Notes is the port to the store this package reads and writes, and all it may ask: every read is one bulk call (or one
// per chunk of keys), so a run's calls do not grow with the projects or the exchanges. *store.Store is the real one.
type Notes interface {
	KVRead(ctx context.Context, project string, keys, prefixes []string, at time.Time) ([]store.KV, error)
	KVHeads(ctx context.Context, project, prefix string) ([]store.KVHead, error)
	KVEdges(ctx context.Context, project string, keys []string, at time.Time) (out, in map[string][]store.Edge, err error)
	KVLink(ctx context.Context, project string, add, del []store.Link) error
	AllAliases(ctx context.Context) ([]string, error)
}

// AutolinkIn is one run: the notes of Project under Prefixes (AutolinkPrefixes when none), and where the report goes.
// Dry prints the counts and the first 20 edges (All: every edge) and writes nothing. Undo, when set, gets each new edge as
// a JSON line {s, p, o, rule} BEFORE the write (a crash between the two leaves a line for an edge not written, whose undo
// is a harmless tombstone, never an edge without its line): what `Undo` takes back. Progress, when set, gets a line at
// most every ProgressEvery as Now tells time, so a long run is never silent. A run assumes it is the one writer of links
// while it runs (between its read of the linked pairs and its write).
type AutolinkIn struct {
	Store    Notes
	Project  string
	Prefixes []string
	Dry      bool
	All      bool
	Undo     io.Writer
	Out      io.Writer
	Progress io.Writer
	Now      func() time.Time
	Roles    system.Roles // the autolink prefixes and what Find reads; zero = defaults
}

// AutolinkOut is what was found, and 1 in Failed when the store refused the write (then nothing was written).
type AutolinkOut struct {
	Found  FindOut
	Failed int
}

// Autolink reads the notes and the pairs already linked among them, finds the new edges their values name and writes
// them in one KVLink call: one transaction, all or nothing.
func Autolink(ctx context.Context, in AutolinkIn) (AutolinkOut, error) {
	var out AutolinkOut
	prog := newProgress(in.Progress, in.Now)
	prefixes := in.Prefixes
	if len(prefixes) == 0 {
		prefixes = AutolinkPrefixes(in.Roles)
	}
	var notes []store.KV
	if len(prefixes) > 0 { // no prefix reads no note: the store reads every note for none
		var err error
		if notes, err = in.Store.KVRead(ctx, in.Project, nil, prefixes, time.Time{}); err != nil {
			return out, err
		}
	}
	prog.say("read %d notes", len(notes))
	aliases, err := in.Store.AllAliases(ctx)
	if err != nil {
		return out, err
	}
	linked, err := linkedPairs(ctx, in.Store, in.Project, notes)
	if err != nil {
		return out, err
	}
	out.Found = Find(FindIn{Notes: notes, Aliases: aliases, Linked: linked, Roles: in.Roles})
	found := out.Found
	prog.say("found %d edges", len(found.Links))
	fmt.Fprintf(in.Out, "keys %d, edges found %d (supersedes %d, decided_by %d, see_also %d), already linked %d\n",
		found.Keys, len(found.Links), found.Supersedes, found.DecidedBy, found.SeeAlso, found.Already)
	for _, r := range []string{RuleNamed, RuleWording, RuleRepeats, RuleChat, RuleCommit, RuleFamily, RuleFile, RuleURL} {
		fmt.Fprintf(in.Out, "rule %s: %d\n", r, found.ByRule[r])
	}
	if in.Dry {
		shown := found.Links
		if !in.All {
			shown = shown[:min(20, len(shown))]
		}
		for _, l := range shown {
			fmt.Fprintf(in.Out, "%s\t%s\t%s\t%s\n", l.S, l.P, l.O, l.Rule)
		}
		return out, nil
	}
	if len(found.Links) == 0 {
		return out, nil
	}
	if err := writeUndo(in.Undo, found.Links); err != nil {
		return out, fmt.Errorf("the undo file cannot be written, so nothing was linked: %w", err)
	}
	if err := in.Store.KVLink(ctx, in.Project, plain(found.Links), nil); err != nil {
		fmt.Fprintf(in.Out, "write: %v\n", err)
		out.Failed = 1
		return out, nil
	}
	fmt.Fprintf(in.Out, "write: ok, %d edges\n", len(found.Links))
	return out, nil
}

// linkedPairs reads the live edges of the notes, out and in, KVEdges per edgesChunk keys: every pair they make.
func linkedPairs(ctx context.Context, st Notes, project string, notes []store.KV) (map[Pair]bool, error) {
	heads := make([]store.KVHead, len(notes))
	for i, n := range notes {
		heads[i] = store.KVHead{Key: n.Key}
	}
	nb, err := neighbours(ctx, st, project, heads)
	if err != nil {
		return nil, err
	}
	linked := map[Pair]bool{}
	for k, os := range nb {
		for _, o := range os {
			linked[PairOf(k, o)] = true
		}
	}
	return linked, nil
}

// plain is the edges a run writes, each by SourceBy: every rule reads them from what a value or a key name already says.
func plain(fs []Found) []store.Link {
	ls := make([]store.Link, len(fs))
	for i, f := range fs {
		ls[i] = f.Link
		ls[i].By = SourceBy
	}
	return ls
}

// ProgressEvery is the least time between two progress lines.
const ProgressEvery = 3 * time.Second

// progress writes a line to w when ProgressEvery has passed since the last one (or the start), as now tells time; with
// no w or no clock it says nothing.
type progress struct {
	w     io.Writer
	now   func() time.Time
	start time.Time
	last  time.Time
}

func newProgress(w io.Writer, now func() time.Time) *progress {
	p := &progress{w: w, now: now}
	if w != nil && now != nil {
		p.start = now()
		p.last = p.start
	}
	return p
}

func (p *progress) say(format string, args ...any) {
	if p.w == nil || p.now == nil {
		return
	}
	if t := p.now(); t.Sub(p.last) >= ProgressEvery {
		p.last = t
		fmt.Fprintf(p.w, "autolink: %s (%s)\n", fmt.Sprintf(format, args...), t.Sub(p.start).Round(time.Second))
	}
}
