// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// SimilarPrefixes are the notes --similar links when none are named: autolink's, less the state that goes old.
var SimilarPrefixes = slices.DeleteFunc(slices.Clone(DefaultPrefixes), func(p string) bool { return p == "now/" || p == "waits/" })

// similarNever are the notes never picked as a neighbour: state of a moment, not knowledge.
var similarNever = []string{"now/", "waits/", "todo/"}

const (
	similarMinLinks = 5
	similarK        = 3
	similarShown    = 30  // pairs a dry run prints
	similarHeadCut  = 120 // characters of each head a dry run prints
	edgesChunk      = 400 // keys per edge read: each is bound twice, far under SQLite's limit
)

// Vectors is the port to the stored head vectors: the vector of each rid that has one. *vector.Index is the real one.
type Vectors interface {
	Get(ctx context.Context, ids []int64) (map[int64][]float32, error)
}

// SimilarIn is one run of autolink --similar: the notes of Project under Prefixes (SimilarPrefixes when none) with fewer
// than MinLinks links (5 when 0) each get an edge to their K nearest notes (3 when 0) whose cosine is at least MinScore.
// Dry prints the counts, the scores and the first pairs, and writes nothing; Batch is the edges per write (LinkBatch when 0).
type SimilarIn struct {
	Store    *store.Store
	Vectors  Vectors
	Project  string
	Prefixes []string
	MinLinks int
	K        int
	MinScore float64
	Dry      bool
	Batch    int
	Out      io.Writer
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
	prefixes := cmpOr(in.Prefixes, SimilarPrefixes)
	minLinks, k := cmpInt(in.MinLinks, similarMinLinks), cmpInt(in.K, similarK)
	heads, err := in.Store.KVHeads(ctx, in.Project, "")
	if err != nil {
		return out, err
	}
	rids := make([]int64, len(heads))
	keyOf := make(map[int64]string, len(heads))
	for i, h := range heads {
		rids[i], keyOf[h.Rid] = h.Rid, h.Key
	}
	raw, err := in.Vectors.Get(ctx, rids)
	if err != nil {
		return out, err
	}
	unit := map[int64][]float32{}
	var targets []vector.Vec
	var subjects []store.KVHead
	for _, h := range heads {
		if u := vector.Unit(raw[h.Rid]); u != nil {
			unit[h.Rid] = u
			if !hasPrefix(h.Key, similarNever) {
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
	var cands []candidate
	seen := map[[2]string]bool{}
	for _, h := range subjects {
		if len(linked[h.Key]) >= minLinks {
			continue
		}
		out.Under++
		u, ok := unit[h.Rid]
		if !ok {
			out.NoVector++
			continue
		}
		near := vector.Nearest(vector.NearestIn{Query: u, Among: targets, K: k, Skip: func(id int64) bool {
			return id == h.Rid || keyOf[id] == h.Key || slices.Contains(linked[h.Key], keyOf[id])
		}})
		for _, n := range near {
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
			out.Links = append(out.Links, store.Link{S: c.s, P: "see_also", O: c.o})
		}
	}
	fmt.Fprintf(in.Out, "keys %d, under %d links %d, no_vector %d, candidate edges %d (score >= %.2f: %d), pairs found from both ends %d\n",
		out.Keys, minLinks, out.Under, out.NoVector, out.Candidates, in.MinScore, len(out.Links), out.Both)
	if in.Dry {
		printSimilar(in.Out, k, cands, heads)
		return out, nil
	}
	out.Failed = writeLinks(ctx, in.Store, in.Project, out.Links, in.Batch, in.Out)
	return out, nil
}

// neighbours returns, for each subject, the keys and pointers its live edges reach, out and in: their number is its
// link count, and a key among them is already linked to it either way.
func neighbours(ctx context.Context, st *store.Store, project string, subjects []store.KVHead) (map[string][]string, error) {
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
				out[key] = append(out[key], e.O)
			}
			for _, e := range ei[key] {
				out[key] = append(out[key], e.S)
			}
		}
	}
	return out, nil
}

// printSimilar is a dry run's view for picking --min-score: the candidates' scores in steps of 0.05, high to low, then the
// first pairs with both heads.
func printSimilar(w io.Writer, k int, cands []candidate, heads []store.KVHead) {
	fmt.Fprintf(w, "scores of the top %d per key, before --min-score:\n", k)
	bins := map[int]int{}
	for _, c := range cands {
		bins[int(math.Floor(float64(c.score)*20+1e-6))]++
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
	for _, c := range cands[:min(similarShown, len(cands))] {
		fmt.Fprintf(w, "%.3f\t%s\t%s\n\t%s: %s\n\t%s: %s\n", c.score, c.s, c.o, c.s, cut(value[c.s], similarHeadCut), c.o, cut(value[c.o], similarHeadCut))
	}
}

// writeLinks writes links in batches of size (LinkBatch when 0), one report line per batch; a refused batch is reported
// and the next one is tried. It returns how many were refused.
func writeLinks(ctx context.Context, st *store.Store, project string, links []store.Link, size int, w io.Writer) int {
	if size <= 0 {
		size = LinkBatch
	}
	failed := 0
	for i := 0; i < len(links); i += size {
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

func cmpOr(a, b []string) []string {
	if len(a) == 0 {
		return b
	}
	return a
}

func cmpInt(a, b int) int {
	if a <= 0 {
		return b
	}
	return a
}
