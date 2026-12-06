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
)

// DefaultPrefixes are the notes autolink reads when none are named.
var DefaultPrefixes = []string{"rule/", "known/", "lesson/", "fact/", "tool/", "lib/", "now/", "waits/", "task/", "sit/", "legend/"}

// LinkBatch is how many edges go into one KVLink call when a batch size is asked for (--similar's default): one bad edge
// refuses its whole batch, and only that one. Autolink writes all its edges in one call unless told otherwise.
const LinkBatch = 200

// The rules that make an edge, named in the report and in the undo file.
const (
	RuleNamed   = "named"     // a value names an existing key (or starts SUPERSEDED)
	RuleWording = "wording"   // supersedes X, replaces X, superseded by X
	RuleRepeats = "kartojasi" // the keys a "kartojasi" value names are one class
	RuleChat    = "chat"      // chat:<id> is where it was decided
	RuleCommit  = "commit"    // <alias>@<sha>
	RuleFamily  = "family"    // the same stem with another date or time suffix
)

// NeverTarget are the notes no generated edge points to: state of a moment goes stale, a link to it outlives it.
var NeverTarget = []string{"now/"}

// familyNever are the folders whose keys are never grouped into families: state and work that goes old.
var familyNever = []string{"now/", "waits/", "todo/"}

const (
	repeatsMax = 6  // keys of one kartojasi value linked pairwise: 15 pairs at most
	familyMax  = 10 // a stem shared by more keys is a word, not a family
)

var (
	keyRefRE        = regexp.MustCompile(`\b[a-z]+(/[A-Za-z0-9._-]+)+`)
	chatRefRE       = regexp.MustCompile(`chat:[0-9]+`)
	supersedesRE    = regexp.MustCompile(`(?i)\b(?:supersedes|replaces)\s+(` + keyRefRE.String() + `)`)
	supersededByRE  = regexp.MustCompile(`(?i)\bsuperseded\s+by\s+(` + keyRefRE.String() + `)`)
	repeatsRE       = regexp.MustCompile(`(?i)\bkartojasi\b`)
	familySuffixRE  = regexp.MustCompile(`^(.+)-(?:[0-9]{4}[a-z]?|[0-9]{4}-[0-9]{2}-[0-9]{2})$`)
	predicateRank   = map[string]int{store.KVSupersedes: 0, "decided_by": 1, "see_also": 2}
	refTrailingCuts = ".,;:)"
)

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

// Find applies the rules of docs/kv-autolink.md to each note: R1 named keys, R2 wording, R3 kartojasi, R4 chat:, R5
// alias@sha, R6 families. An edge never points under NeverTarget, never to itself, never to a key not among the notes
// (pointers chat: and alias@sha aside), and one pair gets one edge: an already linked pair none, and of the edges a run
// makes for one pair the strongest (supersedes, decided_by, see_also; the first in note order among equals).
func Find(in FindIn) FindOut {
	notes := map[string]store.KV{}
	for _, n := range in.Notes {
		notes[n.Key] = n
	}
	out := FindOut{Keys: len(notes), ByRule: map[string]int{}}
	commitRE := commitRef(in.Aliases)
	isKey := func(k string) bool { _, ok := notes[k]; return ok }
	var cands []Found
	add := func(s, p, o, rule string) {
		cands = append(cands, Found{Link: store.Link{S: s, P: p, O: o}, Rule: rule})
	}
	for _, n := range in.Notes {
		named := namedKeys(n, isKey)
		superseded := strings.HasPrefix(n.Value, "SUPERSEDED") || strings.HasPrefix(n.Value, "superseded")
		if superseded {
			for _, o := range named {
				add(o, store.KVSupersedes, n.Key, RuleNamed)
			}
		}
		for _, m := range supersedesRE.FindAllStringSubmatch(n.Value, -1) {
			if o := refKey(m[1], isKey); o != "" {
				add(n.Key, store.KVSupersedes, o, RuleWording)
			}
		}
		for _, m := range supersededByRE.FindAllStringSubmatch(n.Value, -1) {
			if s := refKey(m[1], isKey); s != "" {
				add(s, store.KVSupersedes, n.Key, RuleWording)
			}
		}
		for _, o := range sortedUnique(chatRefRE.FindAllString(n.Value, -1)) {
			add(n.Key, "decided_by", o, RuleChat)
		}
		if !superseded {
			for _, o := range named {
				add(n.Key, "see_also", o, RuleNamed)
			}
		}
		if commitRE != nil {
			for _, o := range sortedUnique(commitRE.FindAllString(n.Value, -1)) {
				add(n.Key, "see_also", o, RuleCommit)
			}
		}
		if repeatsRE.MatchString(n.Value) {
			class := named[:min(repeatsMax, len(named))]
			for i, a := range class {
				for _, b := range class[i+1:] {
					add(a, "see_also", b, RuleRepeats)
				}
			}
		}
	}
	for _, f := range families(in.Notes) {
		newest := f[len(f)-1]
		for _, m := range f[:len(f)-1] {
			add(m, "see_also", newest, RuleFamily)
		}
	}
	keep := pick(cands, in.Linked, &out.Already)
	for i, c := range cands {
		if !keep[i] {
			continue
		}
		out.Links = append(out.Links, c)
		out.ByRule[c.Rule]++
		switch c.P {
		case store.KVSupersedes:
			out.Supersedes++
		case "decided_by":
			out.DecidedBy++
		default:
			out.SeeAlso++
		}
	}
	return out
}

// pick says which candidates are written: none under NeverTarget or to itself, none for a pair already linked (counted in
// already), and for each pair the strongest predicate, the first in candidate order among equals.
func pick(cands []Found, linked map[Pair]bool, already *int) []bool {
	order := make([]int, len(cands))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return predicateRank[cands[a].P] - predicateRank[cands[b].P] })
	keep := make([]bool, len(cands))
	made := map[Pair]bool{}
	for _, i := range order {
		l := cands[i].Link
		if l.S == l.O || hasPrefix(l.O, NeverTarget) {
			continue
		}
		p := PairOf(l.S, l.O)
		switch {
		case linked[p]:
			*already++
		case !made[p]:
			made[p] = true
			keep[i] = true
		}
	}
	return keep
}

// namedKeys returns, sorted, the existing keys a note's value names, itself left out; global/X names the global key X.
func namedKeys(n store.KV, isKey func(string) bool) []string {
	var named []string
	for _, r := range keyRefRE.FindAllString(n.Value, -1) {
		if o := refKey(r, isKey); o != "" && o != n.Key {
			named = append(named, o)
		}
	}
	return sortedUnique(named)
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

// families groups the keys of one folder whose last segment is one stem with a date or time suffix (or none), 2 to
// familyMax of them, folders under familyNever left out; each family is sorted oldest first by the time of the last
// write, the key breaking ties. The families come sorted by their first key.
func families(notes []store.KV) [][]string {
	by := map[string][]store.KV{}
	for _, n := range notes {
		if hasPrefix(n.Key, familyNever) {
			continue
		}
		stem := stemOf(n.Key)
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

// stemOf is a key without its date or time suffix (-1122, -1130b, -2026-11-21), or the key itself when it has none: the
// name a family shares.
func stemOf(key string) string {
	if m := familySuffixRE.FindStringSubmatch(key); m != nil && strings.Contains(m[1], "/") {
		return m[1]
	}
	return key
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

// AutolinkIn is one run: the notes of Project under Prefixes (DefaultPrefixes when none), and where the report goes.
// Dry prints the counts and the first 15 edges (All: every edge) and writes nothing. Batch is the edges per write; 0
// writes all of them in one call, one transaction. Undo, when set and the write went through, gets each written edge as
// a JSON line {s, p, o, rule}: what `Undo` takes back. Progress, when set, gets a line at most every ProgressEvery as Now
// tells time, so a long run is never silent.
type AutolinkIn struct {
	Store    Notes
	Project  string
	Prefixes []string
	Dry      bool
	All      bool
	Batch    int
	Undo     io.Writer
	Out      io.Writer
	Progress io.Writer
	Now      func() time.Time
}

// AutolinkOut is what was found and how many batches were refused.
type AutolinkOut struct {
	Found  FindOut
	Failed int
}

// Autolink reads the notes and the pairs already linked among them, finds the new edges their values name and writes
// them. A refused batch is reported and the next one is tried; nothing of a refused batch goes to Undo.
func Autolink(ctx context.Context, in AutolinkIn) (AutolinkOut, error) {
	var out AutolinkOut
	prog := newProgress(in.Progress, in.Now)
	prefixes := in.Prefixes
	if len(prefixes) == 0 {
		prefixes = DefaultPrefixes
	}
	notes, err := in.Store.KVRead(ctx, in.Project, nil, prefixes, time.Time{})
	if err != nil {
		return out, err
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
	out.Found = Find(FindIn{Notes: notes, Aliases: aliases, Linked: linked})
	found := out.Found
	prog.say("found %d edges", len(found.Links))
	fmt.Fprintf(in.Out, "keys %d, edges found %d (supersedes %d, decided_by %d, see_also %d), already linked %d\n",
		found.Keys, len(found.Links), found.Supersedes, found.DecidedBy, found.SeeAlso, found.Already)
	for _, r := range []string{RuleNamed, RuleWording, RuleRepeats, RuleChat, RuleCommit, RuleFamily} {
		fmt.Fprintf(in.Out, "rule %s: %d\n", r, found.ByRule[r])
	}
	if in.Dry {
		shown := found.Links
		if !in.All {
			shown = shown[:min(15, len(shown))]
		}
		for _, l := range shown {
			fmt.Fprintf(in.Out, "%s\t%s\t%s\t%s\n", l.S, l.P, l.O, l.Rule)
		}
		return out, nil
	}
	size := in.Batch
	if size <= 0 {
		size = max(1, len(found.Links))
	}
	for i := 0; i < len(found.Links); i += size {
		batch := found.Links[i:min(i+size, len(found.Links))]
		prog.say("wrote %d of %d edges", i, len(found.Links))
		if err := in.Store.KVLink(ctx, in.Project, plain(batch), nil); err != nil {
			fmt.Fprintf(in.Out, "batch %d: %v\n", i/size+1, err)
			out.Failed++
			continue
		}
		fmt.Fprintf(in.Out, "batch %d: ok\n", i/size+1)
		if err := writeUndo(in.Undo, batch); err != nil {
			return out, fmt.Errorf("the edges of batch %d are written but the undo file is not: %w", i/size+1, err)
		}
	}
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

func plain(fs []Found) []store.Link {
	ls := make([]store.Link, len(fs))
	for i, f := range fs {
		ls[i] = f.Link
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
