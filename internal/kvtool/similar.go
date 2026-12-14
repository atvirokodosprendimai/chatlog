// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// SimilarDefault is the notes --similar links when none are named: AutolinkPrefixes less NeverLinked.
func SimilarDefault(r system.Roles) []string {
	never := NeverLinked(r)
	return slices.DeleteFunc(AutolinkPrefixes(r), func(p string) bool { return slices.Contains(never, p) })
}

// The defaults of --similar: a note with fewer links than SimilarMinLinks gets its SimilarK nearest.
const (
	SimilarMinLinks = 5
	SimilarK        = 3
)

const (
	similarChunk = 256 // notes looked at between two progress checks, side by side in Workers lanes
	edgesChunk   = 400 // keys per edge read: each is bound twice, far under SQLite's limit
)

// Vectors is the port to the stored head vectors: the vector of each rid that has one. *vector.Index is the real one.
type Vectors interface {
	Get(ctx context.Context, ids []int64) (map[int64][]float32, error)
}

// SimilarIn is one run of autolink --similar: the notes of Project under Prefixes (SimilarDefault when none) with fewer
// than MinLinks links (5 when 0) each get an edge to their K nearest notes (3 when 0) whose cosine is at least MinScore.
// Dry prints the counts, the scores and the first pairs, and writes nothing; Batch is the edges per write (LinkBatch when 0).
// Progress and Now are as in AutolinkIn.
type SimilarIn struct {
	Store    Notes
	Vectors  Vectors
	Project  string
	Prefixes []string
	MinLinks int
	K        int
	MinScore float64
	Dry      bool
	All      bool // with Dry: list every pair at MinScore or above, not the 30 highest
	Clusters bool // with Dry: also group the listed pairs into connected components
	Batch    int
	Out      io.Writer
	Progress io.Writer
	Workers  int // lanes for the nearest-neighbour look, 1 when 0: the caller knows the CPUs
	Now      func() time.Time
	Roles    system.Roles // the autolink and link_never prefixes; zero = defaults
}

// SimilarOut counts the run: Keys under the prefixes, Under of them below MinLinks, NoVector of those with no vector yet,
// Candidates the distinct pairs among each one's K nearest, Both the pairs found again from their other end, Links the
// candidates at MinScore or above as written (or, dry, as they would be), Failed the refused batches.
type SimilarOut struct {
	Keys, Under, NoVector, Candidates, Both int
	Links                                   []store.Link
	Failed                                  int
}

// Similar reads the notes, their links and their stored vectors, finds the nearest neighbours of each under-linked note
// and writes (note see_also neighbour) in batches. A pair is written once, by the note first in key order. The link
// counts are those before the run, so the run's own edges change nothing of whom it picks. The vector look is the
// shell's (the index is a port); who is looked at, the pairs, the header and the dry view are the pure T in domain.
func Similar(ctx context.Context, in SimilarIn) (SimilarOut, error) {
	var out SimilarOut
	prog := newProgress(in.Progress, in.Now)
	prefixes, minLinks, k := in.Prefixes, in.MinLinks, in.K
	if len(prefixes) == 0 {
		prefixes = SimilarDefault(in.Roles)
	}
	never := NeverLinked(in.Roles)
	if minLinks <= 0 {
		minLinks = SimilarMinLinks
	}
	if k <= 0 {
		k = SimilarK
	}
	heads, err := in.Store.KVHeads(ctx, in.Project, "")
	if err != nil {
		return out, err
	}
	rids := make([]int64, len(heads))
	keyOf := make(map[int64]string, len(heads))
	for i, h := range heads {
		rids[i], keyOf[h.Rid] = h.Rid, h.Key
	}
	prog.say("read %d notes", len(heads))
	raw, err := in.Vectors.Get(ctx, rids)
	if err != nil {
		return out, err
	}
	prog.say("read %d vectors", len(raw))
	if len(raw) == 0 && len(heads) > 0 { // an empty or unreadable index would read as every note waiting for a vector
		return out, fmt.Errorf("none of the %d notes has a stored vector: is the server embedding them (chatlog status)?", len(heads))
	}
	unit := map[int64][]float32{}
	var targets []vector.Vec
	var subjects []store.KVHead
	for _, h := range heads {
		if u := vector.Unit(raw[h.Rid]); u != nil {
			unit[h.Rid] = u
			if !hasPrefix(h.Key, never) {
				targets = append(targets, vector.Vec{ID: h.Rid, Unit: u})
			}
		}
		if hasPrefix(h.Key, prefixes) {
			subjects = append(subjects, h)
		}
	}
	out.Keys = len(subjects)
	linked, err := neighbours(ctx, in.Store, in.Project, subjects)
	if err != nil {
		return out, err
	}
	prog.say("read the links of %d notes", len(subjects))
	// who is looked at: under MinLinks and with a vector; then their nearest, side by side, each lane writing only its own
	// slots; then one pass in key order that keeps each pair once, so the result does not depend on the lanes
	subs := make([]domain.Subject, len(subjects))
	for i, h := range subjects {
		_, has := unit[h.Rid]
		subs[i] = domain.Subject{Links: len(linked[h.Key]), HasVector: has}
	}
	lk := domain.Look(domain.LookIn{Subjects: subs, MinLinks: minLinks})
	out.Under, out.NoVector = lk.Under, lk.NoVector
	look := lk.Idx
	near := make([][]vector.Hit, len(look))
	for from := 0; from < len(look); from += similarChunk {
		prog.say("looked at %d of %d notes", from, len(look))
		to := min(from+similarChunk, len(look))
		lanes(to-from, in.Workers, func(j int) {
			h := subjects[look[from+j]]
			near[from+j] = vector.Nearest(vector.NearestIn{Query: unit[h.Rid], Among: targets, K: k, Skip: func(id int64) bool {
				return id == h.Rid || keyOf[id] == h.Key || slices.Contains(linked[h.Key], keyOf[id])
			}})
		})
	}
	looked := make([]domain.Looked, len(look))
	for j, i := range look {
		l := domain.Looked{Key: subjects[i].Key, Near: make([]domain.Neighbour, len(near[j]))}
		for x, n := range near[j] {
			l.Near[x] = domain.Neighbour{Key: keyOf[n.ID], Score: n.Score}
		}
		looked[j] = l
	}
	pairs := domain.Pairs(domain.PairsIn{Looked: looked, MinScore: in.MinScore, By: SimilarBy})
	out.Candidates, out.Both, out.Links = len(pairs.Cands), pairs.Both, linksOut(pairs.Links)
	fmt.Fprint(in.Out, domain.Header(domain.HeaderIn{Keys: out.Keys, MinLinks: minLinks, Under: out.Under, NoVector: out.NoVector,
		Candidates: out.Candidates, Links: len(out.Links), Both: out.Both, MinScore: in.MinScore}).Line)
	if in.Dry {
		hs := make([]domain.Head, len(heads))
		for i, h := range heads {
			hs[i] = domain.Head{Key: h.Key, Value: h.Value}
		}
		fmt.Fprint(in.Out, domain.DryReport(domain.DryIn{K: k, MinScore: in.MinScore, All: in.All, Clusters: in.Clusters, Cands: pairs.Cands, Heads: hs}).Text)
		return out, nil
	}
	out.Failed = writeLinks(ctx, in.Store, in.Project, out.Links, in.Batch, in.Out, prog)
	return out, nil
}

// neighbours returns, for each subject, the keys and pointers its live edges reach, out and in: their number is its
// link count, and a key among them is already linked to it either way.
func neighbours(ctx context.Context, st Notes, project string, subjects []store.KVHead) (map[string][]string, error) {
	out := map[string][]string{}
	for i := 0; i < len(subjects); i += edgesChunk {
		var keys []string
		for _, h := range subjects[i:min(i+edgesChunk, len(subjects))] {
			keys = append(keys, h.Key)
		}
		eo, ei, err := st.KVEdges(ctx, project, keys, time.Time{})
		if err != nil {
			return nil, err
		}
		for key, os := range domain.Neighbours(chunkIn(keys, eo, ei)).ByKey {
			out[key] = append(out[key], os...)
		}
	}
	return out, nil
}

// writeLinks writes links in batches of size (LinkBatch when 0), one report line per batch; a refused batch is reported
// and the next one is tried. It returns how many were refused.
func writeLinks(ctx context.Context, st Notes, project string, links []store.Link, size int, w io.Writer, prog *progress) int {
	if size <= 0 {
		size = LinkBatch
	}
	failed := 0
	for i := 0; i < len(links); i += size {
		prog.say("wrote %d of %d edges", i, len(links))
		batch := links[i:min(i+size, len(links))]
		if err := st.KVLink(ctx, project, batch, nil); err != nil {
			fmt.Fprintf(w, "batch %d: %v\n", i/size+1, err)
			failed++
			continue
		}
		fmt.Fprintf(w, "batch %d: ok\n", i/size+1)
	}
	return failed
}

func hasPrefix(key string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(key, p) })
}

// lanes runs f(0) .. f(n-1) in workers goroutines (1 when fewer), lane w taking w, w+workers, ...; it returns when all
// are done. f must write only what its index owns.
func lanes(n, workers int, f func(i int)) {
	workers = max(1, min(workers, n))
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < n; i += workers {
				f(i)
			}
		}()
	}
	wg.Wait()
}
