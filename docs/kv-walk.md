# kv_read follow: the walk, inverse names, the rank

Up: index.md

Moved out of kv-cas.md (its section 6) when it grew past 60 lines, 2026-12-04.

## kv_read `follow` is a depth (2026-12-04)

- `follow: 0..10`, 5 recommended for recall. 0: no edges; 1: each key's edges, out {p, o} and in {s, p}, the answer byte for byte
  what it was (a test pins it). Outside 0..10 or not a whole number: refused, the message names the range and the recommendation.
- 2 or more: the answer is an object `{keys, reached, truncated?, cap?}`. `keys` is the follow 1 array; `reached` lists the keys
  met walking the edges both ways, depth 2 being the neighbours of the named keys: `{key, head, depth, via: {s, p, o}}`. Each key
  once, at its shortest depth, `via` the first edge (in s, p, o order) that reached it; a named key is never reached again.
  Heads only, never a body; `keys_only` leaves the heads out too. A link's far end that is not a key (a pointer) or is deleted is
  neither returned nor walked; `with_deleted` walks deleted keys at their last value. `at` walks the edges as they stood then.
- Bound: at most 500 reached keys (`store.KVWalkCap`), then `truncated: true` and `cap: 500`, so a hub cannot flood the answer;
  a wide level is read in parts of 400 keys (SQLite's variable limit).
- One implementation: `store.(*Store).KVWalk` (breadth first, a visited set); the HTTP `/kv/read` and the MCP `kv_read` call it,
  and `api.CheckFollow` is the one refusal (the MCP server asks it before converting its float). The CLI has no `kv read`.
- Compat: only follow 2..10 is new (it was refused). A non-whole follow such as 1.5 was read as 1 by the MCP server and is
  refused now; HTTP never took it (a JSON decode error).
- Inverse names (owner's decision 2026-12-04, after a reader took B's in-edge `{s: A, p: supersedes}` for "B supersedes A"):
  an in-edge may carry `inverse`, the predicate as read from its own key (`store.KVInverse`: supersedes superseded_by,
  decided_by decides, blocked_by blocks, fixed_by fixes, affects affected_by, applies_to applied_by, see_also see_also,
  problem_of has_problem, solved_by solves, uses used_by, docs docs_of).
  On follow 1 only with the new flag `inverse` (MCP `1`, HTTP `true`), so follow 1 stays byte for byte; a walk (a new shape)
  always names them, on its keys' in-edges and on `via` when the reached key is the link's object.
- Who stated an edge (task/chatby, 2026-12-06): an edge and a `via` carry `by` (m, src, me) when the link has one, left
  out when unknown, so follow 1 over old edges stays byte for byte. Design: kv-link-by.md.
- Another project's note (task/tunnel, 2026-12-11): a link with `o_project` (a path under the workspace, an alias or a key;
  stored as the key, a subfolder as `<key>/<sub>`) is walked into that project: the object is read in its own and global
  notes and `reached` carries `project` (its path); it is reached, not walked on. An edge's identity is (s, p, o,
  o_project). A `docs` object (a file path, e.g. an island's README) is shown as an object and never read as a note.
- Review fixes: a level's links are gathered from every part, sorted (s, p, o) and taken once, so `via` and the cap cut do not
  depend on where a part was cut; heads are read part by part until the cap; a link object written `global/x` reaches the
  global note and the walk goes on from it; the keys and the walk read one moment (now, when `at` is not given).
- Client: `KVRead` refuses follow 2 or more, naming `KVReadWalk`; `KVReadWalk` against a server older than the walk adds
  "restart it with the new binary" to its refusal. Not tested here: `at` (the store's link times come from the wall clock).
- Rank by a context (owner's decision 2026-12-04, note 2): `context` (string) ranks the reached keys, best first, ties by the
  shorter depth then the walk's order; `limit` (default 20) cuts them; each gets `score`; the answer says `ranked_by`.
  embed = one embed call of the context (bounded 3 s) and the cosine to each key's stored "key: head" vector (kv_search's
  index; a key whose last value has no vector yet scores 0). fts = the bm25 of the context's words (the kv full-text index,
  first 5000 matches), when the embedder is off, fails or is slow. none = both failed: the walk's order, scores 0.
  `rerank` (needs context) sends "key: head" of the best 50 to the configured reranker (`reranker`, bounded 15 s, the same
  client chat_search uses); on any error the order and `ranked_by` stay. `rerank` without context, and `context` below
  follow 2, are refused. No context: no model call (a test counts them). One function `search.(*Service).KVRank`
  behind a `search.Models` port: the real one is the configured `tei.Client`, tests pass a fake (no network).
- `limit` without a context is a cap, never a refusal (2026-12-06, task/kvlimit: the owner's word that context is optional;
  task/kvfollow had refused it, and agents using limit as a plain cap were refused again and again). follow 0 or 1:
  `{keys, truncated?, total}`, the first `limit` keys in key order, `total` the count before the cut. follow 2+: `reached`
  cut to its first `limit` in the walk's order, `truncated` and `total` added; the named keys are never cut. No limit:
  both shapes as before. Client: `KVRead` refuses a limit naming `KVReadPage`; an older server's refusal, its plain array
  or a walk longer than the limit is an error that says to restart the server. Tests: kvlimit_test.go (api, mcpserver);
  kvgolden_test.go pins the ranked answer to the one recorded on af8e145 (fields that hang on the wall clock left out).
- The rerank pool is 50 as asked; chat_search's own pool is 6 because a reranker sharing a GPU with the embedder took 11-20 s
  for 10 texts (search.go rerankPool): on such a host a rank's rerank may run out its 15 s and fall back to the embed order.
- Review fixes (rank): an embed whose index holds no vector of any reached key falls back to the words; a project's own note
  wins its key over a global note of the same key; a score that is not a finite number is dropped (a reranker one fails the
  rerank: JSON cannot carry NaN); `rank_why` lists each way passed over with its error ("embed: ...", "fts: ...",
  "rerank: ..."). The client `KVReadWalk` names a server older than the rank (a context answered without `ranked_by`). MCP:
  `rerank` is a boolean in the schema (1 also taken); `context`, `rerank` or `limit` of a wrong type is refused, not dropped.
- Cost: a ranked read queries the whole notes vector index once (as kv_search does) and reads the latest rows of its hits.
- Not here: scores past the rerank pool stay on the embed or fts scale (the list is not monotone across the 50th item);
  `score` lives on store.Reached (a reviewer would keep it in the api type; left, one field, omitempty).
- Superseded keys (owner's decision 2026-12-04, note 3, after a reader quoted a twice-superseded rule as current): on a walk
  (follow 2+) every named and reached key that a live `supersedes` link points at carries `superseded_by: [newer keys]`
  (store.KVSupersededBy, one batched query on kv_link; follow 1 never sets it, the golden test holds). With a context a stable
  partition after the score sort, and again after a rerank, puts every superseded key below every current one, whatever its
  score; `rank_why` says "superseded: N ranked below the current keys". Without a context: marks only, the walk's order.
  A link whose subject was deleted later still marks its object (the link is live; the owner said "a live supersedes edge"),
  and a supersedes cycle marks both keys; neither is guarded.
- Freshness (owner's decision 2026-12-04, kvsim note 2, after a status question picked 11-22 done/ keys over that day's
  decisions): with a context each score is multiplied by 1/(1 + age_days/30) by its key's last write as of the read's moment
  (rule/ fact/ tool/ stay true until superseded: age_days/180); a negative score is divided instead, so age always demotes.
  Soft, never a cut. Applied after the score sort and again on the reranked head, each time BEFORE the superseded partition,
  so a superseded key stays below every current one however fresh. `rank_why` gets "fresh: ...". The ages come from one
  KVReadFull of the reached keys at the read's moment (api passes it as KVRankIn.Now); no Now (or nothing reached) = no change.
- Objects (2026-12-06, task wakefollow): `KVWalkIn.Objects` also returns each far end that is no key (a pointer) as
  `Reached{Object: true}`, without a head, counted in the cap, never walked on; to tell a deleted key from a pointer it reads
  the names with the deleted rows too, and a deleted key (unless `with_deleted`) is still neither returned nor walked. Off by
  default: kv_read does not set it, its answer is unchanged. The wake list's `follow PREFIX DEPTH` lines (docs/wake.md) walk
  with it, depth DEPTH+1, so the dump and a recall walk alike; no second walk.
- Problem and solution (2026-12-06, task/linktypes; the owner's model: a situation, a problem in it, and once solved
  the problem points to its solution, few links and exact ones): two link kinds, `problem_of` (a problem, lesson/ or
  known/, -> the situation it belongs to: sit/, island/, tool/, a class; inverse `has_problem`) and `solved_by` (a problem
  -> its solution: rule/, tool/, hook/, file:line, a commit; inverse `solves`). `fixed_by` stays valid and is the same
  relation (`store.KVRelation`): no edge is rewritten and its inverse stays `fixes`, so an answer over old edges keeps its
  words (golden test). Order: among one key's out-edges (follow 1) and among one subject's links in a walk's level, the
  solution relation (solved_by, fixed_by) comes first, the rest in (p, o) order as before (`store.kvPredRank`): a recall
  that meets the problem reaches its fix first (among one subject, solved_by is the via it takes). This changes the order
  of follow 1 out-edges for a key that has a fixed_by edge beside others alphabetically before it (affects, blocked_by,
  decided_by): same edges, same bytes per edge. The one list is `store.KVPredicateTable` {name, inverse, meaning}:
  the refusal, the MCP enum and kv_link text, `chatlog kv link` and the seed note take it; `chatlog instructions`,
  skill.md, playbook.md and this file are hand text a test (TestEveryPredicateIsNamed*) checks against it.
