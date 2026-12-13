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
- kv_link add and del take it per edge (MCP item field `by`, HTTP `{s,p,o,by}`, CLI `chatlog kv link [--by] [--del] S P O`,
  which goes through the server socket as `chatlog q` does). Any other value is refused by the store, the whole call with
  it (one bad edge writes nothing, as before): `link S P O: by "X" is not one of m, me, src (or left out)`.
- Stored on the link row: column `kv_link.stated_by TEXT NOT NULL DEFAULT ''` (`by` is an SQL keyword), added by the same
  additive migration as `project`. An older binary names its columns on INSERT and SELECT, so it writes rows with it empty
  and reads as before.
- The edge's identity stays (s, p, o): an add with another `by` appends a row, and the last row decides. An add that says
  no `by` (an older client, a retry) keeps the `by` of the live edge: unknown never erases the owner's word. After a delete
  the edge starts over. An add and a del of one (s, p, o) in one call is refused whatever their `by`. An add from a key to
  itself (the same key in the same scope; global/x and x are one key in the global notes) is refused: a rewritten key keeps
  its old value in its history, so the edge says nothing; a delete of such an edge is taken, so old ones can be removed.
  The same holds for a `supersedes` chain that comes back (A supersedes B while B already leads to A through supersedes
  edges, live or added earlier in the call, within 64 hops): refused with the path `A > B > A`; other predicates may go
  both ways. One pure function decides both (store.linkLoops); kvLink only reads the live supersedes edges for it.
- Read back where edges are read: kv_read follow 1 (out `{p,o,by}`, in `{s,p,by}`), the walk's `via` (follow 2+), the
  offline export (`--from`). Empty `by` is left out of the JSON, so an answer about old edges is byte-for-byte as before.
  Under `"*"` (every project) one (s, p, o) held by several projects reads the strongest `by`: m, then src, then me.
- `/kv/link` answers `stated` (how many links of the request carried a `by`); a server older than `by` leaves it out, and
  the client (CLI and MCP) then says the server dropped it: the edges are written, restart the server and link again.

## The generator: `chatlog kv autolink`
The existing command (rules R1-R6, kv-linkgen.md) is the generator: every edge it writes now carries `by=src`, and it
reads two more pointer kinds. `--similar` edges (nearest by meaning, no pointer) carry `by=me`.
- R7 file: `path.ext:N` or `path.ext:N-M` in a value (the extension starts with a letter, so an IP:port, a time or a
  version is not a file) gives (k see_also path.ext:N). A file inside a URL is the URL's. After a colon a path is part of
  another pointer (`git:alias@sha:path:N`, left to the commit rule), unless the colon ends `file:` (the legend's form);
  after `@` (bob@b.co:5) or `\` (the tail of a Windows path) it is none. A Windows path with `/` is dropped too.
- R8 url: `http://` or `https://` up to a space, quote, angle bracket or one of `[]{}|\^`; trailing `.,;:` cut and a
  `)` the URL did not open (so `.../Foo_(bar)` keeps its own); a bare scheme is none; `http://a,http://b` is two. Gives (k see_also URL).
- A pointer longer than 256 bytes (the store's object bound) is skipped, so one long URL cannot refuse the whole write.
- chat:<id> keeps decided_by (R4) on every prefix, as the live store already holds it; see_also is the default of the new
  kinds. A second run finds nothing new: a pointer that is already an object of the key's edge is a linked pair.
- `--dry` prints the counts per rule and the first 20 edges (`--all`: every one).
- The edges written before this change (55 source + 5375 meaning edges of 2026-12-06) keep `by` unknown: a run skips a
  linked pair, so it does not mark them. Marking them is a separate step (their undo file names each edge and its rule).

## In plain words, the code
- kvLinkShape: if by is not empty and not one of m, me, src, refuse.
- KVLink: the add/del clash compares s, p and o only. Before each add with no by, liveBy reads the edge's last row in the
  scope: live, its by is kept. Each INSERT writes by (stated_by) beside s, p, o, time, deleted, project.
- liveLinks: the last row of each (s, p, o, project) is read with its by; rows of one (s, p, o) are ordered by byRank
  (m 0, src 1, me 2, else 3) and the first kept. Edge and Via carry it.
- plain (the autolink write) sets By "src" on every edge; Find stays the rules. pointers reads the URLs, blanks them, then
  the file lines; each pointer once, in text order, none over 256 bytes.
- Similar: every edge gets By "me".
- api: the handler answers Stated = links of the request with a by; Client.KVLink errors when the answer's Stated differs.
