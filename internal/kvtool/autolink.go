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

// LinkBatch is how many edges go into one KVLink call: one bad edge refuses its whole batch, and only that one.
const LinkBatch = 200

var (
	keyRefRE  = regexp.MustCompile(`\b[a-z]+(/[A-Za-z0-9._-]+)+`)
	chatRefRE = regexp.MustCompile(`chat:[0-9]+`)
)

// FindIn is the notes to read and the project aliases the store knows: alias@<sha> names a commit of that project.
type FindIn struct {
	Notes   []store.KV
	Aliases []string
}

// FindOut is the edges found, in the order of the notes, and how many of each predicate.
type FindOut struct {
	Keys                int
	Links               []store.Link
	Supersedes, SeeAlso int
}

// Find reads in each value the keys of the read it names (not itself), chat:<id> and alias@<sha>. A value that starts
// SUPERSEDED (or superseded) is replaced by the key it names: the edge is (o supersedes k). A pointer named there
// (chat:, alias@sha) is no key and cannot be the subject of an edge: it stays (k see_also o), else its batch would be
// refused on every run.
func Find(in FindIn) FindOut {
	keys := map[string]bool{}
	for _, n := range in.Notes {
		keys[n.Key] = true
	}
	out := FindOut{Keys: len(keys)}
	commitRE := commitRef(in.Aliases)
	for _, n := range in.Notes {
		var objs []string
		for _, o := range keyRefRE.FindAllString(n.Value, -1) {
			if o = strings.TrimRight(o, ".,;:)"); o != n.Key && keys[o] {
				objs = append(objs, o)
			}
		}
		objs = append(objs, chatRefRE.FindAllString(n.Value, -1)...)
		if commitRE != nil {
			objs = append(objs, commitRE.FindAllString(n.Value, -1)...)
		}
		slices.Sort(objs)
		superseded := strings.HasPrefix(n.Value, "SUPERSEDED") || strings.HasPrefix(n.Value, "superseded")
		for _, o := range slices.Compact(objs) {
			if superseded && keys[o] {
				out.Links = append(out.Links, store.Link{S: o, P: "supersedes", O: n.Key})
				out.Supersedes++
			} else {
				out.Links = append(out.Links, store.Link{S: n.Key, P: "see_also", O: o})
				out.SeeAlso++
			}
		}
	}
	return out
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
// Dry prints the first 15 edges and writes nothing; Batch is the edges per write (LinkBatch when 0). Progress, when set,
// gets a line at most every ProgressEvery as Now tells time, so a long run is never silent.
type AutolinkIn struct {
	Store    Notes
	Project  string
	Prefixes []string
	Dry      bool
	Batch    int
	Out      io.Writer
	Progress io.Writer
	Now      func() time.Time
}

// AutolinkOut is what was found and how many batches were refused.
type AutolinkOut struct {
	Found  FindOut
	Failed int
}

// Autolink reads the notes, finds the edges their values name and writes them in batches; an edge already there changes
// nothing. A refused batch is reported and the next one is tried.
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
	out.Found = Find(FindIn{Notes: notes, Aliases: aliases})
	links := out.Found.Links
	prog.say("found %d edges", len(links))
	fmt.Fprintf(in.Out, "keys %d, edges found %d (supersedes %d, see_also %d)\n", out.Found.Keys, len(links), out.Found.Supersedes, out.Found.SeeAlso)
	if in.Dry {
		for _, l := range links[:min(15, len(links))] {
			fmt.Fprintf(in.Out, "%s\t%s\t%s\n", l.S, l.P, l.O)
		}
		return out, nil
	}
	out.Failed = writeLinks(ctx, in.Store, in.Project, links, in.Batch, in.Out, prog)
	return out, nil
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
