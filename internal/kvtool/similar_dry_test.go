// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// pairRow matches a listed pair (score with 3 decimals); histogram rows have 2.
var pairRow = regexp.MustCompile(`(?m)^(\d\.\d{3})\t(\S+)\t(\S+)$`)

func dryHeads(keys ...string) []store.KVHead {
	var hs []store.KVHead
	for _, k := range keys {
		hs = append(hs, store.KVHead{Key: k, Value: "head of " + k})
	}
	return hs
}

func listed(out string) []string {
	var rows []string
	for _, m := range pairRow.FindAllStringSubmatch(out, -1) {
		rows = append(rows, m[1]+" "+m[2]+" "+m[3])
	}
	return rows
}

func TestSimilarDryListsOnlyPairsAtMinScoreHighestFirst(t *testing.T) {
	cands := []candidate{{"rule/a", "rule/d", 0.6}, {"rule/a", "rule/c", 0.9}, {"rule/b", "rule/c", 0.8}, {"rule/a", "rule/b", 0.9}}
	var w bytes.Buffer
	printSimilar(&w, dryView{k: 3, minScore: 0.7}, cands, dryHeads("rule/a", "rule/b", "rule/c", "rule/d"))
	got := strings.Join(listed(w.String()), "|")
	if want := "0.900 rule/a rule/b|0.900 rule/a rule/c|0.800 rule/b rule/c"; got != want {
		t.Fatalf("listed %q, want %q\n%s", got, want, w.String())
	}
	if !strings.Contains(w.String(), "0.60\t1\n") { // the histogram still counts every candidate
		t.Fatalf("histogram lost the pair below --min-score:\n%s", w.String())
	}
}

func TestSimilarDryCapsAt30HighestUnlessAll(t *testing.T) {
	var cands []candidate
	var keys []string
	for i := range 40 { // key order = score order low to high: the first 30 by key are the lowest
		s, o := fmt.Sprintf("rule/k%02d", i), fmt.Sprintf("rule/z%02d", i)
		cands, keys = append(cands, candidate{s, o, float32(0.5 + 0.01*float64(i))}), append(keys, s, o)
	}
	var capped, all bytes.Buffer
	printSimilar(&capped, dryView{k: 3}, cands, dryHeads(keys...))
	printSimilar(&all, dryView{k: 3, all: true}, cands, dryHeads(keys...))
	rows := listed(capped.String())
	if len(rows) != 30 || rows[0] != "0.890 rule/k39 rule/z39" || rows[29] != "0.600 rule/k10 rule/z10" {
		t.Fatalf("capped: %d rows, first %q last %q", len(rows), rows[0], rows[len(rows)-1])
	}
	if n := len(listed(all.String())); n != 40 {
		t.Fatalf("--all listed %d, want 40", n)
	}
}

func TestSimilarDryClustersJoinAChainAndSplitBelowMinScore(t *testing.T) {
	cands := []candidate{{"rule/b", "rule/c", 0.8}, {"rule/e", "rule/f", 0.75}, {"rule/c", "rule/d", 0.6}, {"rule/a", "rule/b", 0.9}}
	var w bytes.Buffer
	printSimilar(&w, dryView{k: 3, minScore: 0.7, clusters: true}, cands, dryHeads("rule/a", "rule/b", "rule/c", "rule/d", "rule/e", "rule/f"))
	want := "clusters of the pairs above: 2\n" +
		"cluster 1: 3 keys, scores 0.900..0.800\n\trule/a: head of rule/a\n\trule/b: head of rule/b\n\trule/c: head of rule/c\n" +
		"cluster 2: 2 keys, scores 0.750..0.750\n\trule/e: head of rule/e\n\trule/f: head of rule/f\n"
	if !strings.HasSuffix(w.String(), want) {
		t.Fatalf("clusters:\n%s\nwant suffix:\n%s", w.String(), want)
	}
	if strings.Contains(w.String(), "\trule/d:") {
		t.Fatalf("rule/d joined below --min-score:\n%s", w.String())
	}
}

// 31 disjoint pairs plus one low pair joining rule/k00 to rule/y00 (rank 32, below the 30 shown): the cluster it makes
// counts (3 keys, first), the 2-key clusters follow by their max score, and only 30 clusters print without --all.
func TestSimilarDryClustersUseEveryPairAndCapAt30(t *testing.T) {
	var cands []candidate
	keys := []string{"rule/y00"}
	for i := range 31 {
		s, o := fmt.Sprintf("rule/k%02d", i), fmt.Sprintf("rule/z%02d", i)
		cands, keys = append(cands, candidate{s, o, float32(0.5 + 0.01*float64(i))}), append(keys, s, o)
	}
	cands = append(cands, candidate{"rule/k00", "rule/y00", 0.49})
	var capped, all bytes.Buffer
	printSimilar(&capped, dryView{k: 3, clusters: true}, cands, dryHeads(keys...))
	printSimilar(&all, dryView{k: 3, clusters: true, all: true}, cands, dryHeads(keys...))
	heads := regexp.MustCompile(`(?m)^cluster \d+: .*$`)
	c, a := heads.FindAllString(capped.String(), -1), heads.FindAllString(all.String(), -1)
	if len(c) != 30 || len(a) != 31 || c[0] != "cluster 1: 3 keys, scores 0.500..0.490" || c[1] != "cluster 2: 2 keys, scores 0.800..0.800" ||
		!strings.Contains(capped.String(), "clusters of the pairs above: 31\n") {
		t.Fatalf("capped %d all %d: %q\n%s", len(c), len(a), c[:min(3, len(c))], capped.String())
	}
}
