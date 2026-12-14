# autolink --similar --dry: ranked pairs and clusters

Up: ../../docs/kv-autolink.md

## Intent
A dry run is how a person picks --min-score and sees which notes say the same thing (to merge them into one
canonical note). Before: it printed the first 30 candidates in key order, whatever --min-score and --all said,
so the strongest pairs (0.85+) were never shown. After: the list is the pairs the header counts (score >=
--min-score, 0 when not given), highest first; --all lifts the cap; --clusters groups those pairs into
connected components.

## Invariants
- A dry run writes nothing (unchanged); the write path and its edges are unchanged.
- The header line and the score histogram are unchanged (the histogram still counts every candidate).
- Listed pairs = exactly the pairs counted as "score >= S: N" in the header, nothing below S.
- Order: score descending; equal scores by subject key, then object key. The same input gives the same output.
- Without --all at most 30 pairs (the 30 highest) and at most 30 clusters; with --all every one.
- A cluster is a connected component of the listed pairs (all of them, not only the 30 shown): a-b and b-c are one
  cluster of 3; a pair below S joins nothing.
- Clusters order: more keys first, then higher max score, then first key. Inside a cluster keys in key order.

## The code in words
These live in the pure T internal/kvtool/domain (DryReport with its unexported rankPairs and clusterPairs); the shell
internal/kvtool only finds the neighbours and maps the store's values in (translate.go).
rankPairs(cands, min): keep each candidate whose score >= min; sort by score high to low, then s, then o.
clusterPairs(pairs): union-find over the keys; each pair joins its two keys; group keys by root; each group
records its size, the highest and lowest pair score inside it; sort as above.
printSimilar: header and histogram as before; then the ranked pairs, the first 30 unless All; then, with
Clusters, "clusters of the pairs above: N" and per cluster "cluster i: K keys, scores MAX..MIN" and one line
per key "\tkey: head" (head cut to 120 characters), the first 30 clusters unless All.
CLI: --clusters goes with --similar and --dry; --all goes with --dry (unchanged) and now reaches --similar.
