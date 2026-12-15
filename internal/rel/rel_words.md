# rel in words

Intent. A note written under a prefix of the role knowledge (system/knowledge, e.g. `note/ draft/`; global/ too) is
told, in the kv_write answer, the 3 notes nearest it, so the writer links the old note in the same turn: a new way
supersedes the old one, a solution solves its problem. With no knowledge prefix (the default) nothing is watched.

Why there is no classifier. A small language model asked for the relation of a pair (one prompt listing the
relations, or one yes/no question per relation) gave one label for every pair, or no for every question, a true
replacement included. What ships is the default: the nearest notes, and the writer judges each. docs/open.md keeps the
idea.

Shape. The logic is the pure T in internal/rel/domain (Budget, NearMax, Watched, Line, KeyOn, ReadConfig: one In and
one Out each, table tests). internal/rel is the thin shell with the same exported API over system.Roles; translate.go
maps the roles and store.GlobalPrefix into the domain In.

Promise (what a caller may believe when kv_write returns): the write is committed exactly as before; when the switch
note is on and the write changed a watched key (in set, at most 3 a write), the answer's `near` holds one line per such
key, its nearest notes on the shelves best first (`note/b near: note/a draft/c - link what applies`, or
`near: none under ...`), then a line naming how they were found when not by meaning, and one naming the keys past the
cap; the lookup (the note read and the nearest notes) ends within 1 s; nothing is linked or written by it; a failure is
a line, never the write's error.

Invariants.
- Off until a note turns it on (the hooks prefix + rel, `hook/rel` by default, = on); another word is said in one line
  and keeps it off. Off as well while the role knowledge names no prefix.
- The nearest of a note are never the note itself (its key in its own scope); the same key in the other scope is another
  note (a project note/x beside global/note/x) and is told.
- By meaning first (one embed call, the kv vectors), within 3/4 of the bound; by words per shelf (store.WordShare),
  started beside it with the whole bound, the answer when the embedder fails or runs out of its share, or a note's
  neighbours have no vector yet (the server embeds notes at its interval, so a burst of writes or a fresh store has
  none). The measure and the step: internal/search/kvnear_words.md.
- No test reaches the network or waits on a clock: fake embedders; the bound is read from the ctx, never reached.

Deferred on purpose.
- A hook note acting on it: the answer is the PostToolUse text of the kv_write tool (a hook note on the post-tool event
  with tool and out can say something on it).
- The relation itself: docs/open.md (the classifier and its two evals).
- The meaning search queries every vector per written key, as kv_search does; a gone client still costs the lookup.

The step, line by line (internal/api/kvrel.go).
1. The roles (one read); the watched keys: changed keys in set under Shelves (the role knowledge), sorted; none ->
   nothing more read, no field.
2. Past 3: the first 3 are looked up, the rest named in one last line.
3. One deadline of Budget from here (the write is committed: a gone client does not cut it).
4. Read the switch note KeyOn (project, else global): a read error -> one line; a bad word -> one line; off -> no field.
5. KVNear for the keys under the deadline: an error -> one line.
6. Each key: Line(key, its nearest keys); then "near: by words, <why>" when any were found by words; then the cap line.
