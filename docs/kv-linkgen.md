# kv autolink: the generator's rules, undo, dangling, offline runs

Up: index.md

Intent: the graph `kv_read follow` walks is too thin (audit 2026-12-04: ~95% of keys under 5 links, 209+ edges to keys
that do not exist). What a value already says is turned into edges by rule, deterministically and with no model; meaning
edges come later from a model per shard and are not this command's work.

Rules of `Find` (pure: the notes and the pairs already linked in, the edges and the rule of each out):
- R1 named: a value naming an existing key (not itself) gives (k see_also o); a value that starts with the
  `superseded_word` role (default `SUPERSEDED`, or it in lower case) gives
  (o supersedes k) for each key it names. `global/X` naming the global key X links X (the walk matches keys as stored,
  and a global key is stored without the prefix).
- R2 wording: `supersedes X` or `replaces X` gives (k supersedes X); `superseded by X` (anywhere) gives (X supersedes k);
  not when the clause before it (back to the last `, ; . (`) says not, never, no longer, reverted or undone.
- R3 repeat: a value that says the `repeat_word` role (default `repeats`, any case, a whole word; `-` turns the rule off)
  names the members of one class: each pair of the first 6 keys it names, in the order it names them, gets
  (a see_also b): 15 pairs at most. The undo file and the report name the rule `repeat`.
- R4 chat: `chat:<id>` gives (k decided_by chat:<id>): the exchange is where it was said.
- R5 commit: `<alias>@<sha>` of a known project alias gives (k see_also alias@sha).
- R7 file: `path.ext:N[-M]` (extension starts with a letter; not after a colon unless `file:`) gives (k see_also it);
  R8 url: an http(s) URL, trailing `.,;:)` cut, gives (k see_also it); URLs are read first and a file inside one is the
  URL's; a pointer over 256 bytes is skipped (task/chatby, kv-link-by.md).
- R6 family: keys of one folder whose last segment is one stem with a suffix the `stem_suffix` role matches at the end
  (a Go regexp; none by default, so no families until it is set; a date or time suffix such as `-1122` or
  `-2026-11-21` is the usual one) or none, 2 to 10 of them, are one family: each older member gets (member see_also
  newest), newest by the time of its last write (the suffix need not order them).
- Never: an object under a `link_never` prefix (none by default; notes that go old), a subject or object that is not a
  live key except the chat: and alias@sha pointers, a self edge, a pair already linked (either way, any predicate) or
  already made by an earlier rule of the same run (the strongest kept: supersedes, then decided_by, then see_also).
  Families leave out the `link_never` prefixes too.
- So a second run over the same store finds nothing new.

Writing (`Autolink`): the pairs already linked are read first (KVEdges, 400 keys a call); the new edges go in ONE
KVLink call (one transaction: one bad edge writes nothing, the exit is non-zero). `--undo-file F` (refused when F
exists; created only when there is an edge to write) gets each new edge as a JSON line {s,p,o,rule} BEFORE the write, so
a crash between the two leaves a line for an edge never written (its undo is a harmless tombstone), never an edge without
its line. `--undo F` deletes exactly those edges in one transaction (a tombstone each, so kv_read at still sees them as
they stood). Every edge a run writes says by=src (task/chatby, kv-link-by.md); the undo file still names each edge with
its rule. A run expects to be the one writer of links while it runs (way 10): a second writer between its read and its
write could make it add an edge that writer also added, and its undo would then take both.

Dangling (`--dangling`): read from every live key, an edge whose subject is no live key, or whose object reads as a key
(prefix/name, and its first segment is a live key's first segment, so docs/x.md or projd/... are pointers, not
keys) and is no live key, is printed with a fix and why: `repoint` to X for `global/X` when X is live (`global`),
`repoint` to the newest live member of the gone end's family (`family`), else `delete` (`gone`); a repoint under a
`link_never` prefix or
onto the other end is a delete. An edge with no live end is not read: no walk from a live key reaches it. The output is
a plan (head line, then fix, s, p, o, new s, new o, why, tab-separated): filter it by hand (grep), then
`--apply PLAN` writes it in one transaction. Print is free; apply is the main session's run.

Offline (`--from FILE`): a kv_read answer saved to a file (prefixes [""], follow 1, one JSON array) stands in for the
store: `--dry` and `--dangling` run on it with no store (no aliases, so no commit edges). in.json -> T -> out, as the
rest of the tools.

