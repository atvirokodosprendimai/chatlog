# kv islands: propose applies_to island/<name> edges from the words of a head

Up: ../../docs/kv-autolink.md

## Intent
Most global lesson/ and known/ notes about one island carry no `applies_to island/<name>` edge, so the wake and the
channel cannot tell an island's notes from everyone's. `chatlog kv islands` reads a kv_read answer on stdin and prints a
kv_link plan on stdout: one proposed edge per note whose head names exactly one island. It is pure: it writes nothing to
any store; a person reads the plan and the summary, filters it, and links what is right.

## Why a subcommand and not an autolink mode
autolink reads the store (or an export with --from) and writes by=src edges in one transaction; every mode of it shares
that store path and four modes are already mutually exclusive flags. This T has another input (stdin, any kv_read
answer), another output (a plan of JSON lines for kv_link add) and another claim (by=me: a guess from words, not a
pointer read). As a flag it would add a fifth exclusive mode and bypass the store path the others share; as
`kv islands` it is one function and a thin command.

## Invariants
- Islands are only the keys island/<name> (or global/island/<name>) present in the input; a node is never invented.
- island/common is never proposed by words.
- Candidates: global notes (project global, or a key spelled global/...) whose key, without global/, starts lesson/ or
  known/; not a counter (<note>/sightings, knowpush.Counter); with no applies_to island/* out-edge already.
- The code knows no island. A head names an island by the node's own name as a word; a words file (--words FILE) adds
  words per island. A words-file line whose island is not among the input's nodes is ignored.
- Exactly one island matched: one edge {s: global/<key>, p: applies_to, o: island/<name>, by: me}; two or more:
  ambiguous, no edge; none: no edge.
- Matching is case-insensitive on word boundaries: alpha does not match alphabet. A file word written =Word keeps its
  case (=Alfa matches Alfa, not alfa); word* is a stem; - turns the island's own name off, for a name that is also an
  ordinary word. A node is a live global note island/<name>: a project's island/x key or a deleted node names no island.
- Edges are sorted by s; the same input gives the same bytes.
- Each island's words are compiled into one regexp once per call, never per note.

## The words file
One line per island: `island<TAB>word word ...`; a blank line or a line starting with # is skipped. Refused, with its
line number: no tab, an island that is no single name (no slash), no word, an island named twice, a word that is only =
or *, or holds * before its end. Example (made-up islands):

    alpha	a-l =Alfa alpi*
    zeta	- zt9

## The code in words
ParseIslandWords(r): read line by line, skip blank and # lines, cut at the first tab, check the island and each word as
above, keep island -> words.
wordsRE(words): one case-insensitive regexp: each word quoted (a =Word inside a case-kept group, a stem word* as the stem
and \w*), joined by |, a word boundary on both sides.

IslandLinks(in):
1. Walk the notes once. A live global note whose key, without global/, is island/<name> with no further slash adds
   <name> to the island set.
2. For each island of the set except common: its words are its own name (unless the file gives it -) and the file's
   words for it; one regexp of them.
3. Walk the notes again in key order. A note that is not a candidate (not global, not lesson/ or known/, or a counter)
   is counted skipped. A candidate whose out-edges already apply to an island (knowpush.Islands) is counted linked.
4. For the rest: the islands whose regexp matches the head, in name order.
5. One island: an edge, counted for that island, its subject global/ and the key without global/ (kv_link files an
   edge under the caller's project unless the subject is spelled global/). Two or more: ambiguous, with the key and the
   islands. None: counted.
6. Notes are walked in the order of their keys without global/, so the edges come out sorted by s.

IslandPlan(in): decode in.Notes as a JSON array of notes (a kv_read answer); refuse anything else; run IslandLinks with
in.Words; write each edge as one JSON line to in.Out; write the summary to in.Summary: the counts (notes, islands,
candidates, skipped, already linked, edges, ambiguous, none), then the edges per island (every island, zero too), then
each ambiguous key with its islands.

CLI: `chatlog kv islands [--words FILE]` takes no arguments; it parses the words file (a refusal names the file and the
line, and nothing is printed), reads the command's reader (stdin), writes the plan to its writer (stdout) and the summary
to its error writer (stderr).
