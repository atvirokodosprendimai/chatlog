# Scope filter in the wake dump: words before the code

## Why
A project session's wake loads the listed prefixes whole and the recent keys. Many global notes belong to one group of
projects only: they link to a scope node (`<scope><name>`, the scope role, docs/system.md) by the scope_edge word. A
project outside that group paid for every such note at wake. The filter leaves them out unless the wake follows the node.

## The promise
- With the scope role holding none (the default) nothing is filtered: no edge is read for it, and the dump is as before.
- A GLOBAL note (KV.Project is the global project) whose out-edges link, by the scope_edge word, to one or more scope
  nodes is left out of a listed prefix and of the recent keys, unless the wake follows at least one of those nodes.
- "Follows": one of the follow lines' prefixes (Layered.FollowPrefixes: global then project lines, a line of depth 0
  counts too) starts the node, a global/ spelling the same. A follow line `<scope><x>` (or `<scope>`) brings x's notes
  back.
- A note with no scope edge loads exactly as before. A project note is never filtered.
- Each prefix counts what it left out: LOADED says ` scope-skipped=N` after its count (and after ` heads`), the prefix's
  header in the outline and the dump adds `; N scope notes left out (<nodes> not followed: a wake follow line that
  starts the node brings them)`, the nodes those notes were linked to, sorted, each once.
- The recent keys count theirs: LOADED says `recent=K scope-skipped=N` only when N > 0.
- A filtered prefix (fresh= or linked=) does not count the scope notes as older keys.

## Invariants
- No schema change.
- Edges are read in batches per prefix through edgesOf, only for the global notes the prefix kept, never one store
  call per key; a prefix with no global note, or a wake with no scope role, reads no edges for the filter.
- Follow sections (follow.go) are not filtered: a follow walk is asked for on purpose (deferred).

## The code in plain English
- scope.go: `ScopeNodes(edges, roles)`: the objects of the edges whose predicate is the scope_edge word and that start
  with the scope prefix (a global/ spelling too), cut to `<scope><first segment>`, sorted, each once; none with no scope
  role. `Followed(follows, node)`: a non-empty follow prefix, global/ trimmed, starts the node. Both are exported:
  package knowpush filters the channel's knowledge lines with them.
  `scopeSkip(notes, out, follows, roles) (kept, skipped, nodes)`: for each note in order: a project note is kept; else
  its edges are out[key] and, when the bare key differs, out[bare key] too; no node: kept; one followed: kept; else
  counted as skipped and its nodes added.
- list.go: layerBuilder holds the follows: Build reads them from in.Layered.FollowPrefixes(), or with only List set from
  a Layered whose global layer is that List. Prefix gets ScopeSkipped and Scopes. In layer(), after the read and after
  keepFresh, leaveOutScopes reads the kept global notes' edges (edgesOf) and scopeSkip drops what is not followed.
  older() subtracts ScopeSkipped. counts() appends ` scope-skipped=N` when N > 0. The outline and the dump header
  append scopesLeft(): "" when none.
- recent.go: RecentIn gets Follows and Roles; Recent gets ScopeSkipped. readRecent, after the edges are hung on the
  notes, runs scopeSkip with the same out map and returns the kept notes and the count.
- extra.go: DumpIn.Loaded writes `recent=K scope-skipped=N` when N > 0.
- The caller passes RecentIn.Follows (l.FollowPrefixes()) and the Roles to BuildIn and RecentIn.

## Deferred
- Follow sections are not filtered.
- The recent section's own header does not name the nodes; the LOADED line counts them.
- The channel's push (internal/knowpush) decides the same question with its own code; the two agree only while both
  read the same roles.
