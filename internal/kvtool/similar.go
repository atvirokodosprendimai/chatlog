// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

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
	similarChunk   = 256 // notes looked at between two progress checks, side by side in Workers lanes
	similarShown   = 30  // pairs a dry run prints
	similarHeadCut = 120 // characters of each head a dry run prints
	edgesChunk     = 400 // keys per edge read: each is bound twice, far under SQLite's limit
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

type candidate struct {
	s, o  string
	score float32
}

// Similar reads the notes, their links and their stored vectors, finds the nearest neighbours of each under-linked note
// and writes (note see_also neighbour) in batches. A pair is written once, by the note first in key order. The link
// counts are those before the run, so the run's own edges change nothing of whom it picks.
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
	var look []int
	for i, h := range subjects {
		if len(linked[h.Key]) >= minLinks {
			continue
		}
		out.Under++
		if _, ok := unit[h.Rid]; !ok {
			out.NoVector++
			continue
		}
		look = append(look, i)
	}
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
	var cands []candidate
	seen := map[[2]string]bool{}
	for j, i := range look {
		h := subjects[i]
		for _, n := range near[j] {
			o := keyOf[n.ID]
			pair := [2]string{min(h.Key, o), max(h.Key, o)}
			if seen[pair] {
				out.Both++
				continue
			}
			seen[pair] = true
			cands = append(cands, candidate{s: h.Key, o: o, score: n.Score})
		}
	}
	out.Candidates = len(cands)
	for _, c := range cands {
		if float64(c.score) >= in.MinScore {
			out.Links = append(out.Links, store.Link{S: c.s, P: "see_also", O: c.o, By: SimilarBy})
		}
	}
	fmt.Fprintf(in.Out, "keys %d, with fewer than %d links: %d, no_vector %d, candidate edges %d (score >= %.2f: %d), pairs found from both ends %d\n",
		out.Keys, minLinks, out.Under, out.NoVector, out.Candidates, in.MinScore, len(out.Links), out.Both)
	if in.Dry {
		printSimilar(in.Out, dryView{k: k, minScore: in.MinScore, all: in.All, clusters: in.Clusters}, cands, heads)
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
		for _, key := range keys {
			for _, e := range eo[key] {
				o := e.O
				if e.OProject != "" {
					o += "@" + e.OProject // a link all the same, but not to this project's key of the name
				}
				out[key] = append(out[key], o)
			}
			for _, e := range ei[key] {
				out[key] = append(out[key], e.S)
			}
		}
	}
	return out, nil
}

// dryView is what a dry run prints: k for the histogram title, the pairs at minScore or above, every one when all
// (else the similarShown highest), and with clusters their connected components.
type dryView struct {
	k             int
	minScore      float64
	all, clusters bool
}

// printSimilar is a dry run's view for picking --min-score and finding notes that say the same: the candidates'
// scores in steps of 0.05, high to low, then the pairs at minScore or above, highest first, with both heads, then
// (clusters) the groups those pairs join.
func printSimilar(w io.Writer, v dryView, cands []candidate, heads []store.KVHead) {
	fmt.Fprintf(w, "scores of the top %d per key, before --min-score:\n", v.k)
	bins := map[int]int{}
	for _, c := range cands {
		bins[int(math.Floor(float64(c.score)*20))]++ // no rounding up: a bin holds only what --min-score at its floor writes
	}
	keys := make([]int, 0, len(bins))
	for b := range bins {
		keys = append(keys, b)
	}
	slices.Sort(keys)
	for _, b := range slices.Backward(keys) {
		fmt.Fprintf(w, "%.2f\t%d\n", float64(b)/20, bins[b])
	}
	value := make(map[string]string, len(heads))
	for _, h := range heads {
		value[h.Key] = h.Value
	}
	pairs := rankPairs(cands, v.minScore)
	for _, c := range pairs[:shown(len(pairs), v.all)] {
		fmt.Fprintf(w, "%.3f\t%s\t%s\n\t%s: %s\n\t%s: %s\n", c.score, c.s, c.o, c.s, cut(value[c.s], similarHeadCut), c.o, cut(value[c.o], similarHeadCut))
	}
	if !v.clusters {
		return
	}
	groups := clusterPairs(pairs)
	fmt.Fprintf(w, "clusters of the pairs above: %d\n", len(groups))
	for i, g := range groups[:shown(len(groups), v.all)] {
		fmt.Fprintf(w, "cluster %d: %d keys, scores %.3f..%.3f\n", i+1, len(g.keys), g.max, g.min)
		for _, key := range g.keys {
			fmt.Fprintf(w, "\t%s: %s\n", key, cut(value[key], similarHeadCut))
		}
	}
}

// shown is how many of n a dry run prints: all of them, or at most similarShown.
func shown(n int, all bool) int {
	if all {
		return n
	}
	return min(n, similarShown)
}

// rankPairs returns the candidates whose score is at least minScore (the ones the header counts), highest score
// first; equal scores by subject, then object, so the order never depends on how they were found.
func rankPairs(cands []candidate, minScore float64) []candidate {
	var out []candidate
	for _, c := range cands {
		if float64(c.score) >= minScore {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b candidate) int {
		if a.score != b.score {
			return cmp.Compare(b.score, a.score)
		}
		return cmp.Or(strings.Compare(a.s, b.s), strings.Compare(a.o, b.o))
	})
	return out
}

// cluster is one connected component of pairs: its keys in key order and the highest and lowest pair score inside.
type cluster struct {
	keys     []string
	max, min float32
}

// clusterPairs joins the two keys of each pair (union-find) and returns the components: more keys first, then the
// higher max score, then the first key.
func clusterPairs(pairs []candidate) []cluster {
	parent := map[string]string{}

	root := func(k string) string {
		for parent[k] != k {
			parent[k] = parent[parent[k]] // path halving
			k = parent[k]
		}
		return k
	}
	for _, p := range pairs {
		for _, k := range []string{p.s, p.o} {
			if _, ok := parent[k]; !ok {
				parent[k] = k
			}
		}
		if a, b := root(p.s), root(p.o); a != b {
			parent[max(a, b)] = min(a, b)
		}
	}
	byRoot := map[string]*cluster{}
	for _, p := range pairs {
		r := root(p.s)
		g, ok := byRoot[r]
		if !ok {
			g = &cluster{max: p.score, min: p.score}
			byRoot[r] = g
		}
		g.max, g.min = max(g.max, p.score), min(g.min, p.score)
	}
	for k := range parent {
		g := byRoot[root(k)]
		g.keys = append(g.keys, k)
	}
	out := make([]cluster, 0, len(byRoot))
	for _, g := range byRoot {
		slices.Sort(g.keys)
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b cluster) int {
		return cmp.Or(cmp.Compare(len(b.keys), len(a.keys)), cmp.Compare(b.max, a.max), strings.Compare(a.keys[0], b.keys[0]))
	})
	return out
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

// cut returns s cut to n characters, an ellipsis marking the cut.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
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
