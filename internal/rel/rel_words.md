# rel in words (2026-12-11; the classifier taken out the same night)

Intent. A note written to rule/, known/, lesson/ or fact/ (global/ too) is told, in the kv_write answer, the 3 notes
nearest it, so the writer links the old note in the same turn (global/rule/invalidate-superseded-1931): a new way
supersedes the old one, a solution solves its problem. Owner 2026-12-11 00:06 (global/rule/kv-relation-classifier-0006)
asked for the relation itself from a small classifier, with a default without it past 1 s.

Why there is no classifier. Measured that night: qwen3-0.6b with one prompt of the 7 relations gave one label for every
pair (main: `solves` 123/123, known/qwen3-relation-eval-0017; this agent: `same` 8/8, the list reversed or as letters
too), and with one yes/no question per relation answered no to every question for 9 of 9 real pairs, a true replacement
among them (global/known/qwen3-yesno-relation-0100; main: known/qwen3-yesno-eval-0022). The owner, 00:33: no classifier
in the hooks. What ships is the default: the nearest notes, and the writer judges each. docs/open.md keeps the idea.

Promise (what a caller may believe when kv_write returns): the write is committed exactly as before; when hook/rel is on
and the write changed a watched key (in set, at most 3 a write), the answer's `near` holds one line per such key, its
nearest notes on the shelves best first (`rule/b near: rule/a known/c - link what applies`, or `near: none under ...`),
then a line naming how they were found when not by meaning, and one naming the keys past the cap; the lookup (the note
read and the nearest notes) ends within 1 s; nothing is linked or written by it; a failure is a line, never the write's
error.

Invariants.
- Off until a note turns it on (hook/rel = on); another word is said in one line and keeps it off.
- The nearest of a note are never the note itself (its key in its own scope); the same key in the other scope is another
  note (a project rule/x beside global/rule/x) and is told.
- By meaning first (one embed call, the kv vectors), within 3/4 of the bound; by words per shelf (store.WordShare),
  started beside it with the whole bound, the answer when the embedder fails or runs out of its share, or a note's
  neighbours have no vector yet (the server embeds notes at its interval, so a burst of writes or a fresh store has
  none). The measure and the step: internal/search/kvnear_words.md.
- No test reaches the network or waits on a clock: fake embedders; the bound is read from the ctx, never reached.

Deferred on purpose.
- A hook note acting on it: the answer is the PostToolUse text of mcp__chatlog__kv_write (a `hook/on/posttool/<name>`
  note with tool and out can say something on it).
- The relation itself: docs/open.md (the classifier and its two evals).
- The meaning search queries every vector per written key, as kv_search does; a gone client still costs the lookup.

The step, line by line (internal/api/kvrel.go).
1. The watched keys: changed keys in set under Shelves, sorted; none -> nothing read, no field.
2. Past 3: the first 3 are looked up, the rest named in one last line.
3. One deadline of Budget from here (the write is committed: a gone client does not cut it).
4. Read hook/rel (project, else global): a read error -> one line; a bad word -> one line; off -> no field.
5. KVNear for the keys under the deadline: an error -> one line.
6. Each key: Line(key, its nearest keys); then "near: by words, <why>" when any were found by words; then the cap line.
