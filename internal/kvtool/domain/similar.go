// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	similarShown   = 30  // pairs and clusters a dry run prints without All
	similarHeadCut = 120 // characters of each head a dry run prints
)

// Cand is a candidate pair: a note, its neighbour and the cosine between them.
type Cand struct {
	S, O  string
	Score float32
}

// Subject is an under-linked-note candidate: its link count and whether it has a vector.
type Subject struct {
	Links     int
	HasVector bool
}

// LookIn is the subjects in key order and the least links a note may have without being looked at.
type LookIn struct {
	Subjects []Subject
	MinLinks int
}

// LookOut is the subjects to look the nearest notes of (their indexes, in order), how many are under MinLinks, and how
// many of those have no vector yet.
type LookOut struct {
	Idx             []int
	Under, NoVector int
}

// Look picks who is looked at: the subjects with fewer than MinLinks links and a vector.
func Look(in LookIn) LookOut {
	var out LookOut
	for i, s := range in.Subjects {
		if s.Links >= in.MinLinks {
			continue
		}
		out.Under++
		if !s.HasVector {
			out.NoVector++
			continue
		}
		out.Idx = append(out.Idx, i)
	}
	return out
}

// Neighbour is a note near another, with its cosine.
type Neighbour struct {
	Key   string
	Score float32
}

// Looked is a subject's key and its nearest notes, best first.
type Looked struct {
	Key  string
	Near []Neighbour
}

// PairsIn is the subjects looked at in key order with their nearest notes, the least score that is written and who
// states the edges.
type PairsIn struct {
	Looked   []Looked
	MinScore float64
	By       string
}

// PairsOut is the distinct candidate pairs, how many were found again from their other end, and the edges at MinScore or
// above (note see_also neighbour).
type PairsOut struct {
	Cands []Cand
	Both  int
	Links []Link
}

// Pairs keeps each pair once, by the note first in key order of those looked at, so the result does not depend on the
// lanes that found the neighbours, and makes the edges of the candidates at MinScore or above.
func Pairs(in PairsIn) PairsOut {
	var out PairsOut
	seen := map[[2]string]bool{}
	for _, l := range in.Looked {
		for _, n := range l.Near {
			pair := [2]string{min(l.Key, n.Key), max(l.Key, n.Key)}
			if seen[pair] {
				out.Both++
				continue
			}
			seen[pair] = true
			out.Cands = append(out.Cands, Cand{S: l.Key, O: n.Key, Score: n.Score})
		}
	}
	for _, c := range out.Cands {
		if float64(c.Score) >= in.MinScore {
			out.Links = append(out.Links, Link{S: c.S, P: PredSeeAlso, O: c.O, By: in.By})
		}
	}
	return out
}

// HeaderIn is the counts of a run: Keys under the prefixes, MinLinks, Under of them below it, NoVector of those, the
// candidates, the links at MinScore or above and the pairs found from both ends.
type HeaderIn struct {
	Keys, MinLinks, Under, NoVector, Candidates, Links, Both int
	MinScore                                                 float64
}

// HeaderOut is the line a run prints first.
type HeaderOut struct{ Line string }

// Header is the first line of a --similar run, dry or not.
func Header(in HeaderIn) HeaderOut {
	return HeaderOut{Line: fmt.Sprintf("keys %d, with fewer than %d links: %d, no_vector %d, candidate edges %d (score >= %.2f: %d), pairs found from both ends %d\n",
		in.Keys, in.MinLinks, in.Under, in.NoVector, in.Candidates, in.MinScore, in.Links, in.Both)}
}

// Head is a note's key and its value, which a dry run shows cut.
type Head struct{ Key, Value string }

// DryIn is what a dry run prints: K for the histogram title, the candidates, the heads of the notes, the pairs at
// MinScore or above (every one when All, else the highest 30), and with Clusters their connected components.
type DryIn struct {
	K        int
	MinScore float64
	All      bool
	Clusters bool
	Cands    []Cand
	Heads    []Head
}

// DryOut is the text a dry run prints after its header.
type DryOut struct{ Text string }

// DryReport is a dry run's view for picking --min-score and finding notes that say the same: the candidates' scores in
// steps of 0.05, high to low, then the pairs at MinScore or above, highest first, with both heads, then (Clusters) the
// groups those pairs join.
func DryReport(in DryIn) DryOut {
	var b strings.Builder
	fmt.Fprintf(&b, "scores of the top %d per key, before --min-score:\n", in.K)
	bins := map[int]int{}
	for _, c := range in.Cands {
		bins[int(math.Floor(float64(c.Score)*20))]++ // no rounding up: a bin holds only what --min-score at its floor writes
	}
	keys := make([]int, 0, len(bins))
	for k := range bins {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range slices.Backward(keys) {
		fmt.Fprintf(&b, "%.2f\t%d\n", float64(k)/20, bins[k])
	}
	value := make(map[string]string, len(in.Heads))
	for _, h := range in.Heads {
		value[h.Key] = h.Value
	}
	pairs := rankPairs(in.Cands, in.MinScore)
	for _, c := range pairs[:shown(len(pairs), in.All)] {
		fmt.Fprintf(&b, "%.3f\t%s\t%s\n\t%s: %s\n\t%s: %s\n", c.Score, c.S, c.O, c.S, cut(value[c.S], similarHeadCut), c.O, cut(value[c.O], similarHeadCut))
	}
	if !in.Clusters {
		return DryOut{Text: b.String()}
	}
	groups := clusterPairs(pairs)
	fmt.Fprintf(&b, "clusters of the pairs above: %d\n", len(groups))
	for i, g := range groups[:shown(len(groups), in.All)] {
		fmt.Fprintf(&b, "cluster %d: %d keys, scores %.3f..%.3f\n", i+1, len(g.keys), g.max, g.min)
		for _, key := range g.keys {
			fmt.Fprintf(&b, "\t%s: %s\n", key, cut(value[key], similarHeadCut))
		}
	}
	return DryOut{Text: b.String()}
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
func rankPairs(cands []Cand, minScore float64) []Cand {
	var out []Cand
	for _, c := range cands {
		if float64(c.Score) >= minScore {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Cand) int {
		if a.Score != b.Score {
			return cmp.Compare(b.Score, a.Score)
		}
		return cmp.Or(strings.Compare(a.S, b.S), strings.Compare(a.O, b.O))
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
func clusterPairs(pairs []Cand) []cluster {
	parent := map[string]string{}

	root := func(k string) string {
		for parent[k] != k {
			parent[k] = parent[parent[k]] // path halving
			k = parent[k]
		}
		return k
	}
	for _, p := range pairs {
		for _, k := range []string{p.S, p.O} {
			if _, ok := parent[k]; !ok {
				parent[k] = k
			}
		}
		if a, b := root(p.S), root(p.O); a != b {
			parent[max(a, b)] = min(a, b)
		}
	}
	byRoot := map[string]*cluster{}
	for _, p := range pairs {
		r := root(p.S)
		g, ok := byRoot[r]
		if !ok {
			g = &cluster{max: p.Score, min: p.Score}
			byRoot[r] = g
		}
		g.max, g.min = max(g.max, p.Score), min(g.min, p.Score)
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

// cut returns s cut to n characters, an ellipsis marking the cut.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
