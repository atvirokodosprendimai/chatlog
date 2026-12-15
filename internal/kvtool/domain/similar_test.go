// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestLook(t *testing.T) {
	subs := []Subject{{5, true}, {2, false}, {0, true}, {1, true}}
	for _, c := range []struct {
		name string
		in   LookIn
		want LookOut
	}{
		{"the under-linked with a vector are looked at", LookIn{subs, 5}, LookOut{[]int{2, 3}, 3, 1}},
		{"a higher bound takes the first too", LookIn{subs, 6}, LookOut{[]int{0, 2, 3}, 4, 1}},
		{"every note linked enough", LookIn{subs, 0}, LookOut{}},
		{"no subjects", LookIn{nil, 5}, LookOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Look(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestPairs(t *testing.T) {
	looked := []Looked{
		{"rule/a", []Neighbour{{"rule/b", 0.5}, {"rule/d", 0.25}}},
		{"rule/b", []Neighbour{{"rule/c", 0.75}, {"rule/a", 0.5}}},
	}
	for _, c := range []struct {
		name string
		in   PairsIn
		want PairsOut
	}{
		{"each pair once, found again from the other end counted", PairsIn{looked, 0.5, "me"}, PairsOut{
			Cands: []Cand{{"rule/a", "rule/b", 0.5}, {"rule/a", "rule/d", 0.25}, {"rule/b", "rule/c", 0.75}}, Both: 1,
			Links: []Link{{S: "rule/a", P: "see_also", O: "rule/b", By: "me"}, {S: "rule/b", P: "see_also", O: "rule/c", By: "me"}}}},
		{"a high bound writes none", PairsIn{looked, 0.9, "me"}, PairsOut{
			Cands: []Cand{{"rule/a", "rule/b", 0.5}, {"rule/a", "rule/d", 0.25}, {"rule/b", "rule/c", 0.75}}, Both: 1}},
		{"nothing looked at", PairsIn{nil, 0.5, "me"}, PairsOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Pairs(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestHeader(t *testing.T) {
	for _, c := range []struct {
		name string
		in   HeaderIn
		want HeaderOut
	}{
		{"the counts of a run", HeaderIn{Keys: 6, MinLinks: 5, Under: 5, NoVector: 1, Candidates: 5, Links: 3, Both: 3, MinScore: 0.5},
			HeaderOut{"keys 6, with fewer than 5 links: 5, no_vector 1, candidate edges 5 (score >= 0.50: 3), pairs found from both ends 3\n"}},
		{"nothing", HeaderIn{MinLinks: 5}, HeaderOut{"keys 0, with fewer than 5 links: 0, no_vector 0, candidate edges 0 (score >= 0.00: 0), pairs found from both ends 0\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Header(c.in); got != c.want {
				t.Fatalf("got %q want %q", got.Line, c.want.Line)
			}
		})
	}
}

func heads(keys ...string) []Head {
	var hs []Head
	for _, k := range keys {
		hs = append(hs, Head{Key: k, Value: "head of " + k})
	}
	return hs
}

// The dry view: the histogram counts every candidate, the pairs listed are those at MinScore or above highest first with
// both heads (cut at 120 characters), the clusters are the components of those pairs.
func TestDryReport(t *testing.T) {
	long := strings.Repeat("x", 130)
	for _, c := range []struct {
		name string
		in   DryIn
		want DryOut
	}{
		{"only pairs at the min score, highest first, equal scores by key", DryIn{K: 3, MinScore: 0.7,
			Cands: []Cand{{"rule/a", "rule/d", 0.6}, {"rule/a", "rule/c", 0.9}, {"rule/b", "rule/c", 0.8}, {"rule/a", "rule/b", 0.9}}, Heads: heads("rule/a", "rule/b", "rule/c", "rule/d")},
			DryOut{"scores of the top 3 per key, before --min-score:\n0.85\t2\n0.80\t1\n0.60\t1\n" +
				"0.900\trule/a\trule/b\n\trule/a: head of rule/a\n\trule/b: head of rule/b\n" +
				"0.900\trule/a\trule/c\n\trule/a: head of rule/a\n\trule/c: head of rule/c\n" +
				"0.800\trule/b\trule/c\n\trule/b: head of rule/b\n\trule/c: head of rule/c\n"}},
		{"clusters join a chain and split below the min score", DryIn{K: 3, MinScore: 0.7, Clusters: true,
			Cands: []Cand{{"rule/b", "rule/c", 0.8}, {"rule/e", "rule/f", 0.75}, {"rule/c", "rule/d", 0.6}, {"rule/a", "rule/b", 0.9}},
			Heads: heads("rule/a", "rule/b", "rule/c", "rule/d", "rule/e", "rule/f")},
			DryOut{"scores of the top 3 per key, before --min-score:\n0.85\t1\n0.80\t1\n0.75\t1\n0.60\t1\n" +
				"0.900\trule/a\trule/b\n\trule/a: head of rule/a\n\trule/b: head of rule/b\n" +
				"0.800\trule/b\trule/c\n\trule/b: head of rule/b\n\trule/c: head of rule/c\n" +
				"0.750\trule/e\trule/f\n\trule/e: head of rule/e\n\trule/f: head of rule/f\n" +
				"clusters of the pairs above: 2\n" +
				"cluster 1: 3 keys, scores 0.900..0.800\n\trule/a: head of rule/a\n\trule/b: head of rule/b\n\trule/c: head of rule/c\n" +
				"cluster 2: 2 keys, scores 0.750..0.750\n\trule/e: head of rule/e\n\trule/f: head of rule/f\n"}},
		{"a head over 120 characters is cut with an ellipsis", DryIn{K: 1, MinScore: 0.5, Cands: []Cand{{"a/x", "a/y", 0.5}}, Heads: []Head{{"a/x", long}, {"a/y", "short"}}},
			DryOut{"scores of the top 1 per key, before --min-score:\n0.50\t1\n" +
				"0.500\ta/x\ta/y\n\ta/x: " + strings.Repeat("x", 120) + "…\n\ta/y: short\n"}},
		{"no candidates: the title only", DryIn{K: 3, MinScore: 0.5, Clusters: true}, DryOut{"scores of the top 3 per key, before --min-score:\nclusters of the pairs above: 0\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DryReport(c.in); got != c.want {
				t.Fatalf("got\n%s\nwant\n%s", got.Text, c.want.Text)
			}
		})
	}
}

// Without All at most 30 pairs (the 30 highest) and at most 30 clusters; with All every one. A cluster is a component of
// all the listed pairs, not only the 30 shown.
func TestDryReportCaps(t *testing.T) {
	var forty, thirtyOne []Cand
	var fortyKeys, thirtyOneKeys []string
	for i := range 40 { // key order = score order low to high: the first 30 by key are the lowest
		s, o := fmt.Sprintf("rule/k%02d", i), fmt.Sprintf("rule/z%02d", i)
		forty, fortyKeys = append(forty, Cand{s, o, float32(0.5 + 0.01*float64(i))}), append(fortyKeys, s, o)
	}
	thirtyOneKeys = []string{"rule/y00"}
	for i := range 31 {
		s, o := fmt.Sprintf("rule/k%02d", i), fmt.Sprintf("rule/z%02d", i)
		thirtyOne, thirtyOneKeys = append(thirtyOne, Cand{s, o, float32(0.5 + 0.01*float64(i))}), append(thirtyOneKeys, s, o)
	}
	thirtyOne = append(thirtyOne, Cand{"rule/k00", "rule/y00", 0.49}) // a low pair joining rule/k00 to rule/y00: rank 32, below the 30 shown
	type view struct {
		pairs                                     int
		firstPair, lastPair                       string
		clusterHeads                              int
		firstCluster, secondCluster, clustersLine string
	}
	pairRow := regexp.MustCompile(`(?m)^(\d\.\d{3})\t(\S+)\t(\S+)$`)
	clusterRow := regexp.MustCompile(`(?m)^cluster \d+: .*$`)
	clustersLine := regexp.MustCompile(`(?m)^clusters of the pairs above: \d+$`)
	for _, c := range []struct {
		name string
		in   DryIn
		want view
	}{
		{"30 highest pairs without All", DryIn{K: 3, Cands: forty, Heads: heads(fortyKeys...)}, view{pairs: 30, firstPair: "0.890\trule/k39\trule/z39", lastPair: "0.600\trule/k10\trule/z10"}},
		{"every pair with All", DryIn{K: 3, All: true, Cands: forty, Heads: heads(fortyKeys...)}, view{pairs: 40, firstPair: "0.890\trule/k39\trule/z39", lastPair: "0.500\trule/k00\trule/z00"}},
		{"30 clusters without All, the cluster of a pair below the cap counts", DryIn{K: 3, Clusters: true, Cands: thirtyOne, Heads: heads(thirtyOneKeys...)},
			view{30, "0.800\trule/k30\trule/z30", "0.510\trule/k01\trule/z01", 30, "cluster 1: 3 keys, scores 0.500..0.490", "cluster 2: 2 keys, scores 0.800..0.800", "clusters of the pairs above: 31"}},
		{"every cluster with All", DryIn{K: 3, Clusters: true, All: true, Cands: thirtyOne, Heads: heads(thirtyOneKeys...)},
			view{32, "0.800\trule/k30\trule/z30", "0.490\trule/k00\trule/y00", 31, "cluster 1: 3 keys, scores 0.500..0.490", "cluster 2: 2 keys, scores 0.800..0.800", "clusters of the pairs above: 31"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := DryReport(c.in).Text
			rows := pairRow.FindAllString(text, -1)
			hds := clusterRow.FindAllString(text, -1)
			got := view{pairs: len(rows), clusterHeads: len(hds), clustersLine: clustersLine.FindString(text)}
			if len(rows) > 0 {
				got.firstPair, got.lastPair = rows[0], rows[len(rows)-1]
			}
			if len(hds) > 1 {
				got.firstCluster, got.secondCluster = hds[0], hds[1]
			}
			if got != c.want {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}
