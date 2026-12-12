# kv autolink: links from what a value names, and --similar by the stored vectors

Up: index.md

## What it does (task/kvsim, 2026-12-04)
- `chatlog kv autolink [--dry] [PREFIX...]`: each note's value is read for an existing key, `chat:<id>` and `<alias>@<sha>`;
  each becomes (k see_also o), a value starting SUPERSEDED makes (o supersedes k). Batches of 200; a refused batch is
  reported, the rest go, the exit is non-zero. Unchanged by this branch except speed and progress.
- `chatlog kv autolink --similar [--min-links 5] [--k 3] [--min-score S] [--dry] [PREFIX...]`: each live note under the
  prefixes (default autolink's, less now/ waits/ todo/) with fewer than --min-links live edges (out + in) gets (note
  see_also neighbour) to its --k nearest notes by the cosine of the head vectors the server already stored (kv-vectors,
  "key: value" of each key's last row). No embedder call. A neighbour is never the note itself, a now/ waits/ todo/ note,
  or one already linked either way; a pair is written once (by the note first in key order); a note whose last row has no
  vector yet is counted `no_vector`; an index with no vector of any note is an error.
- `--dry` prints `keys N, with fewer than N links: M, no_vector X, candidate edges C (score >= S: E), pairs found from both
  ends B`, the candidates' scores in 0.05 steps (floor, so a bin holds what `--min-score` at its floor writes), then the E
  pairs the header counts (score >= `--min-score`, 0 when not given), highest score first (ties by subject, then object
  key), with both heads cut to 120 characters: the 30 highest, every one with `--all`. A write without `--min-score` is
  refused; NaN and values outside -1..1 too.
- `--dry --clusters` (task/simdump, 2026-12-07) also prints `clusters of the pairs above: N` and each connected component of
  those E pairs (union-find over all of them, not only the 30 shown: a-b and b-c are one cluster, a pair under the score
  joins nothing) as `cluster i: K keys, scores MAX..MIN` and one `\tkey: head` line per key in key order; more keys first,
  then the higher max score. The first 30 clusters, every one with `--all`. It is the list for merging notes that say the
  same into one canonical note (kv_link supersedes from the old ones). Before 2026-12-07 a dry run printed the first 30
  candidates in key order whatever `--min-score` and `--all` said (known/autolink-similar-dry-cap-0136). Words:
  internal/kvtool/similar_words.md.
- The link counts are those before the run: a rerun gives a note still under --min-links its next nearest.

The rules of the plain run (R1-R6, what is never linked), the undo file, `--dangling` with `--apply PLAN` and `--from FILE`
(task/linkgen, 2026-12-06): kv-linkgen.md.

## kv islands: applies_to island edges proposed from head words (task/islwake)
- `chatlog kv islands [--words FILE] < KV_READ.json > plan.jsonl 2> summary.txt`: reads a kv_read answer (JSON array of
  notes with key, value, project, optional out), prints one kv_link add line per edge {s: global/<key>, p: applies_to,
  o: island/<name>, by: me} (the subject spelled global/ so the edge lands on the global note from any project's
  session), sorted by s, and on stderr the counts (per island, ambiguous with their islands, none, already linked).
  Writes no store.
- Only the live global island/<name> nodes in the input are islands (common never by words); candidates are global
  lesson/ and known/ notes, not counters, with no applies_to island/* edge; a head names an island by the node's name as
  a word, and by the words a words file gives it (`island<TAB>word word ...`; =Word keeps case, word* a stem, - turns the
  name off); exactly one island gives an edge. The code holds no island names: each deployment keeps its own words file.
  Words: internal/kvtool/islands_words.md.
- A subcommand, not an autolink mode: autolink reads the store and writes by=src edges; this is stdin to a plan, by=me.

## How it works
pipe: store.KVHeads (each live key in the project's scope with its last rid, one query) + store.KVEdges (one query per 400
keys) + vector.Load/Get (the chunks rows of kind kv, and the kv-vectors chromem dir until doctor --fix recorded it copied;
read only, nothing created) -> kvtool.Similar (pure: vector.Unit,
vector.Nearest top-K per note, lanes side by side, one merge in key order) -> KVLink in batches of 200 (writeLinks, shared
with autolink). kvtool reads the store only through the `Notes` port (KVRead, KVHeads, KVEdges, KVLink, AllAliases).
Progress: a line to stderr at most every 3 s, by the clock passed in (a fake in tests).

## Measured (host-1, generated store: 5300 keys x3 rows, 4000 edges, 101 projects, 20k exchanges of 8 KB)
- autolink --dry: 11.1 s, of which store.Projects 11.05 s (two counts per project, a scan of the exchanges each: no index on
  exchanges.pkey; the laptop store is gigabytes, so >600 s there). Autolink needed only the aliases: store.AllAliases (one
  query) -> 72 ms.
- --similar --dry, 1024-d vectors, 5300 notes: 31.4 s (every candidate sorted per note) -> 12.0 s (top-K kept, Skip asked
  only of what would enter) -> 1.84 s (8 lanes).
- Tests bound the store calls, not wall time: 3000 generated notes, autolink 2 calls, --similar 1 + ceil(n/400).

## Not here
- `chatlog project ls` still uses Projects (the counts are its output): slow on a big store until exchanges.pkey has an index.
- The CLI loads the whole kv-vectors dir into memory (chromem loads every file; older rows keep their vectors).
- A chromem file the server replaces while the CLI loads it fails the load (an error names the dir and says run again).
- No live run against the laptop store from here (main runs --dry there and picks --min-score).
