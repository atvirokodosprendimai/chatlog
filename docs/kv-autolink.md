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
  ends B`, the candidates' scores in 0.05 steps (floor, so a bin holds what `--min-score` at its floor writes) and the first
  30 pairs with both heads cut to 120 characters. A write without `--min-score` is refused; NaN and values outside -1..1 too.
- The link counts are those before the run: a rerun gives a note still under --min-links its next nearest.

## The generator's rules (task/linkgen, 2026-12-06; words before the code)
Intent: the graph `kv_read follow` walks is too thin (audit 2026-12-04: ~95% of keys under 5 links, 209+ edges to keys
that do not exist). What a value already says is turned into edges by rule, deterministically and with no model; meaning
edges come later from a model per shard and are not this command's work.

Rules of `Find` (pure: the notes and the pairs already linked in, the edges and the rule of each out):
- R1 named: a value naming an existing key (not itself) gives (k see_also o); a value that starts SUPERSEDED gives
  (o supersedes k) for each key it names. `global/X` naming the global key X links X (the walk matches keys as stored,
  and a global key is stored without the prefix).
- R2 wording: `supersedes X` or `replaces X` gives (k supersedes X); `superseded by X` (anywhere) gives (X supersedes k).
- R3 kartojasi: a value that says `kartojasi` (Lithuanian "it repeats") names the members of one class: each pair of the
  keys it names gets (a see_also b), a before b in key order; at most the first 6 named keys, 15 pairs.
- R4 chat: `chat:<id>` gives (k decided_by chat:<id>): the exchange is where it was said.
- R5 commit: `<alias>@<sha>` of a known project alias gives (k see_also alias@sha).
- R6 family: keys in the same folder whose last segment is the same stem with a date or time suffix (`-1122`, `-1130b`,
  `-2026-11-21`) or none, 2 to 10 of them, are one family: each older member gets (member see_also newest), newest by the
  time of its last write (a 4-digit suffix is a date or a time of day, so the suffix cannot order them).
- Never: an object under now/ (state of a moment), a subject or object that is not a live key except the chat: and
  alias@sha pointers, a self edge, a pair already linked (either way, any predicate) or already made by an earlier rule of
  the same run (the strongest kept: supersedes, then decided_by, then see_also). Families leave out now/ waits/ todo/.
- So a second run over the same store finds nothing new.

Writing (`Autolink`): the pairs already linked are read first (KVEdges, 400 keys a call); the new edges go in ONE
KVLink call (one transaction: one bad edge writes nothing) unless --batch is set; `--undo-file F` writes each added edge
as a JSON line {s,p,o,rule}; `--undo F` deletes exactly those edges in one transaction (a tombstone each, so kv_read at
still sees them as they stood). The store has no per-edge author field (by=src|me is undecided, waits/m/human/q1204/mem-02):
the undo file is the mark.

Dangling (`--dangling`): an edge whose object looks like a key (prefix/name, no `chat:`, no `@`, no `://`) that is not a
live key, or whose subject is no live key, is listed with a proposed fix: `repoint` to X for `global/X` when X is a live
key, `repoint` to the newest live member of the object's family when the family has one, else `delete`. It prints only;
`--dangling --apply` writes the plan in one transaction and is for the main session to run.

## How it works
pipe: store.KVHeads (each live key in the project's scope with its last rid, one query) + store.KVEdges (one query per 400
keys) + vector.OpenRead/Get (the kv-vectors chromem dir, read only, never created) -> kvtool.Similar (pure: vector.Unit,
vector.Nearest top-K per note, lanes side by side, one merge in key order) -> KVLink in batches of 200 (writeLinks, shared
with autolink). kvtool reads the store only through the `Notes` port (KVRead, KVHeads, KVEdges, KVLink, AllAliases).
Progress: a line to stderr at most every 3 s, by the clock passed in (a fake in tests).

## Measured (dc-ocr1, generated store: 5300 keys x3 rows, 4000 edges, 101 projects, 20k exchanges of 8 KB)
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
