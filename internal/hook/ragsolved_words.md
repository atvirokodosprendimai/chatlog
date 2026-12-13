# A rag says the solutions it already knows (ragSolved)

Up: ../../docs/hooks.md

## Intent
A rag (hook note action `rag [prefixes]`) finds notes similar to an error and says their keys. A problem note that
already has a solution (an out-edge `solved_by`, or `fixed_by`, its older name: `store.KVRelation`) is said with that
solution first, so the session can follow it instead of solving the problem again (a setup's own rule may say to follow
solved_by first; chatlog only says what it knows).

## The change
- `hook.ragFind` (the one rag search, every rag action) keeps, per rag, which stored note each said key is.
- `hook.ragSolved` (new, beside it) reads, for each rag whose search answered, the keys `hookon.Pick` will say: their
  out-edges through `Store.KVEdges` (the one-hop link read that `kv_read follow 1` answers with), one read per project the
  keys live in; keeps the edges whose relation is solved_by; reads the solutions' heads through `Store.KVRead`, one read per
  project the solutions live in (an edge's o_project when set, else the problem's scope).
- `hookon.Act` (pure) gets `Solved`: per rag name, per said key, its solutions `{Key, Head}`. For a rag present there it
  says, in Pick's order, one line `SOLVED: <problem> -> <solution>: <head>` per solution (head's first line, cut to
  `SolvedHead` bytes; a solution with no note, a pointer like chat:1 or repo@sha, has no `: <head>`), at most `MaxSolved`
  per problem; then the keys with none on one line `memory[ xN] open: k1 k2`. A rag absent from `Solved` (its edges were
  not read) says its keys as before: `memory[ xN]: k1 k2`, never a claim that they are open.

## Line by line (ragSolved)
1. For each rag name with found notes: keys = hookon.Pick(found, note's prefixes, note's minscore) (the same pure pick Act
   runs, so the keys read are the keys said). None: nothing to read.
2. Group the keys by the project their note lives in (own and global notes: the rag's project scope; a used project's
   note: that project).
3. Per group: KVEdges(ctx, project, stored keys, now), on the event's context, not the search's shared deadline (a slow
   meaning search must not leave the links no time). Err: logged ("links not read, no key said open"), that rag is left
   out of Solved (it speaks as today). Done.
4. For each key, each out-edge with KVRelation(p) == solved_by, up to MaxSolved distinct names: a solution {Key: o, the
   project to read it in}; o@label when the edge names another project; o with the problem's own @label when the problem
   is a used project's note (said key@label) and the edge names none. A name already taken for this key (a solved_by and
   a fixed_by to one solution) is skipped and takes no place of the cap.
5. Group the solutions by read project; per project two KVReads (store.WithUses: a plain name read as kv_read reads it),
   the plain names and the names under global/ apart (a global row comes back as its bare key, which a plain name's row
   would share); of rows of one name, the project's own (or global's, where it has none) wins over a used project's. A
   head is the value's first line. A read that fails: logged, the solutions are still said, without heads.
6. Solved[rag name][said key] = its solutions; a rag whose edges were all read is present even when no key has one.

## Promise
When a rag acts and its edges were read, every key it says that has a live solved_by or fixed_by out-edge is said first
as SOLVED with that solution; every other key it says is marked open. A failed read never blocks the call and never says
open of a key whose edges were not read.

## Deferred
- The act gate's recall (`actRecall`, gate.go) searches "the way a rag does" but is no rag action: it still says keys only.
- Solutions of solutions (depth 2) are not walked: one hop, as follow 1.
- A solution that is itself deleted is still named by its edge if the edge is live (the edge read decides).
- Two notes of one bare name (a global `known/x` and the project's own `known/x`) are one key to a rag (`ragSaid` says both
  bare): their links are read together in the project's scope.
- A rag whose links in one project fail to read says none of its keys open, though the other projects' links were read.
- A rag whose every key is solved says no `memory xN` line, so the count is not in the text (the HookOn row keeps it).
- An edge's o_project label is the one KVEdges gives in the scope the links were read in; for a used project's problem
  that is the used project's view of the label.
