# Island filter in the wake dump: words before the code

## Why
A project session's wake loads the listed prefixes whole (lesson/, rule/ ...) and the recent keys. Many global notes
belong to one island only: they applies_to an island node (island/<name>). A project that does not follow that island
paid for every such note at wake (one wake held 169 of 431 global lesson heads about islands). The channel already
leaves island knowledge out for a session that does not follow the island (internal/channel/channel.go knowledge);
the wake dump did not.

## The promise
- A GLOBAL note (KV.Project is the global project) whose out-edges applies_to one or more island nodes is left out of
  a listed prefix and of the recent keys, unless the wake follows at least one of those islands.
- "Follows" is the same decision the channel makes: knowpush.Islands(out) names the islands, knowpush.Followed(follows,
  island) says one is followed, with follows = the follow lines' prefixes (Layered.FollowPrefixes: global then project
  lines, a line of depth 0 counts too). A follow line island/<x> (or island/) brings x's notes back.
- A note with no island edge loads exactly as today. A project note is never filtered.
- With no island note left out the dump text and the LOADED line are byte for byte as before.
- Each prefix counts what it left out: LOADED says ` island-skipped=N` after its count (and after ` heads`), the
  prefix's header in the outline and the dump adds `; N island notes left out (island/<names> not followed: a wake
  follow line island/<name> brings them)`, the names those notes applied to, sorted, each once.
- The recent keys count theirs: LOADED says `recent=K island-skipped=N` only when N > 0.
- A filtered prefix (fresh= or linked=) does not count the island notes as older keys.

## Invariants
- No schema change; no copy of Islands or Followed.
- Edges are read in batches per prefix through edgesOf, only for the global notes the prefix kept, never one store
  call per key; a prefix with no global note reads no edges.
- Follow sections (follow.go) are not filtered: a follow walk is asked for on purpose (deferred).

## The code in plain English
- island.go: `islandSkip(notes, out, follows) (kept, skipped, islands)`: for each note in order: a project note is
  kept; else its edges are out[key] and, when the bare key differs, out[bare key] too; knowpush.Islands of them; none:
  kept; one followed: kept; else counted as skipped and its island names added. The names come back sorted, each once.
- list.go: layerBuilder holds the follows: Build reads them from in.Layered.FollowPrefixes(), or with only List set from
  a Layered whose global layer is that List (the same parse). Prefix gets IslandSkipped and Islands. In layer(), after
  the read and after keepFresh, the kept global notes' edges are read (edgesOf) and islandSkip drops what is not
  followed. older() subtracts IslandSkipped. counts() appends ` island-skipped=N` when N > 0. The outline and the dump
  header append islandsLeft(): "" when none.
- recent.go: RecentIn gets Follows; Recent gets IslandSkipped. readRecent, after the edges are hung on the notes,
  runs islandSkip with the same out map and returns the kept notes and the count.
- extra.go: DumpIn.Loaded writes `recent=K island-skipped=N` when N > 0.
- cmd/chatlog/wake.go: RecentIn gets Follows: l.FollowPrefixes().

## Deferred
- Follow sections are not filtered.
- The recent section's own header does not name the islands; the LOADED line counts them.
