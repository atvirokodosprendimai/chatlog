// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package kvtool keeps the notes in order: autolink turns the references written inside values into links, sweep
// soft-deletes the notes gone stale. It is the shell: it reads the store, the roles and the vector index, writes the
// edges and the reports, and hands plain values to the pure T in internal/kvtool/domain (translate.go maps them).
package kvtool

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool/domain"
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
	RuleNamed   = domain.RuleNamed   // a value names an existing key (or starts with the superseded word)
	RuleWording = domain.RuleWording // supersedes X, replaces X, superseded by X
	RuleRepeats = domain.RuleRepeats // the keys a value saying the repeat word names are one class
	RuleChat    = domain.RuleChat    // chat:<id> is where it was decided
	RuleCommit  = domain.RuleCommit  // <alias>@<sha>
	RuleFamily  = domain.RuleFamily  // the same stem with another suffix (the stem_suffix role)
	RuleFile    = domain.RuleFile    // path.ext:N or path.ext:N-M
	RuleURL     = domain.RuleURL     // http:// or https://
)

// Who stated the edges this package writes (store.KVBy): autolink reads them from pointers in values, --similar only
// guesses them by meaning, so its edges are the tool's own claim.
const (
	SourceBy  = store.BySource
	SimilarBy = store.ByMe
)

// The predicates the rules write (store.KVSupersedes is the third).
const (
	PredSeeAlso   = domain.PredSeeAlso
	PredDecidedBy = domain.PredDecidedBy
)

// Pair is two ends of a link in key order: a pair is linked whatever the direction or the predicate.
type Pair = domain.Pair

// PairOf is the pair of a and b.
func PairOf(a, b string) Pair { return domain.NewPair(domain.PairIn{A: a, B: b}).Pair }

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
func Find(in FindIn) FindOut { return findOut(domain.Find(findIn(in))) }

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
	df := domain.Find(findIn(FindIn{Notes: notes, Aliases: aliases, Linked: linked, Roles: in.Roles}))
	out.Found = findOut(df)
	found := out.Found
	prog.say("found %d edges", len(found.Links))
	fmt.Fprint(in.Out, domain.Report(domain.ReportIn{Found: df, Dry: in.Dry, All: in.All}).Text)
	if in.Dry {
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
	return domain.Linked(domain.LinkedIn{ByKey: nb}).Pairs, nil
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
