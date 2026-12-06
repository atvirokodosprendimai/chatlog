# kv_link by: who stated an edge, and the source edges the generator writes

Up: index.md

## Intent (task/chatby, 2026-12-06)
A recall walks kv_link edges and weighs what it meets by who said it: the owner's word binds, a source pointer holds until
its sha changes, the session's own claim loses to both. Until now an edge did not say who made it, so a model's guess and
the owner's decision read the same. The owner decided 2026-12-06: a real field on the edge, not a predicate prefix; the
missing source edges (~3000 keys under 5 links) come from a generator, never by hand.

## The field
- `by` on an edge: `m` (the owner said it; the chat:<id> where he said it lives in the subject's value or a decided_by
  edge), `me` (the session's own claim), `src` (generated from a pointer in a value), or empty (unknown: every edge written
  before, and every edge an older client writes).
- kv_link add and del take it per edge (MCP item field `by`, HTTP `{s,p,o,by}`, CLI `chatlog kv link --by`). Any other
  value is refused, the whole call with it (one bad edge writes nothing, as before).
- It is stored on the link row: column `kv_link.by TEXT NOT NULL DEFAULT ''`, added by the same additive migration as
  `project`. An older binary names its columns on INSERT and SELECT, so it writes rows with `by` empty and reads as before.
- The edge's identity stays (s, p, o): writing the same edge again with another `by` appends a row, and the last row
  decides, as for a delete. An add and a del of the same (s, p, o) in one call is refused whatever their `by`.
- Read back where edges are read: kv_read follow 1 (out `{p,o,by}`, in `{s,p,by}`), the walk's `via` (follow 2+), the
  offline export (`--from`). Empty `by` is left out of the JSON, so an answer about old edges is byte-for-byte as before.

## The generator: `chatlog kv autolink`
The existing command (rules R1-R6, kv-linkgen.md) is the generator: every edge it writes now carries `by=src`, and it
reads two more pointer kinds. `--similar` edges (nearest by meaning, no pointer) carry `by=me`.
- R7 file: `path.ext:N` or `path.ext:N-M` in a value (the extension starts with a letter, so an IP:port or a time is not
  a file) gives (k see_also path.ext:N). A file inside a URL is the URL's, not a file.
- R8 url: `http://` or `https://` up to a space, quote or angle bracket, trailing `.,;:)` cut, gives (k see_also URL).
- A pointer longer than 256 bytes (the store's object bound) is skipped, so one long URL cannot refuse the whole write.
- chat:<id> keeps decided_by (R4) on every prefix, as the live store already holds it; see_also is the default of the new
  kinds. A second run finds nothing new: a pointer already an object of the key's edge is a linked pair.
- `--dry` prints the counts per rule and the first 20 edges (`--all`: every one).

## In plain words, the code
- kvLinkShape: if by is not one of "", "m", "me", "src", refuse "link S P O: by must be m, me or src".
- KVLink: the add/del clash compares s, p and o only. Each INSERT writes by beside s, p, o, time, deleted, project.
- liveLinks: the last row of each (s, p, o, project) is read with its by; Edge and Via carry it.
- Find: every candidate is made with By "src". fileRefRE and urlRefRE are read after chat and commit; URLs are taken out
  of the text before files are matched; a ref over 256 bytes is dropped.
- Similar: every edge gets By "me".
