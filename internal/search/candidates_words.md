# Vector candidates from SQLite chunks, in words

Up: ../../docs/storage.md (the intent, PROMISE and DEFERRED of the storage task; this file is the vector-search part).

Shape. The pure parts (the page sizes, which hits of a page are new, which notes are taken and when the loop ends) are
the T in internal/search/domain (FirstPage, Widen, AskSize, Unseen, Take, Answer, Done). internal/search is the shell:
it asks the source, reads the live notes and keeps them in a list the domain cites by place; translate.go maps the
store and index types into the domain's In and back. Where this file says kvTake, kvFirstPage or widen, read the
domain func of that name.

## Intent
A vector search asks SQLite's `chunks` table for its nearest vectors (vec1's `vec1_cos_distance` over `chunks.vec`) when
chunks covers the kind asked, for a query of that many floats: no chromem index is open and chunks holds the kind at that
length; or every vector chatlog recorded (a kv row in kv_vec, an exchange with an embedded_sha) has a chunk of that length
and those chunks are at least as many as the chromem index's vectors. A count alone is not enough: rows of no note or of
another model's length could match the count while a note is missing. Otherwise chromem answers exactly as before: a chunks table filled only in part
(the normal state while doctor --fix or the embed-time writer is filling it) never hides a note that has only a chromem
vector. kv_search reads the live notes (`KVLatestWith`, 87% of its time on a store of 20960 notes) only for the top
candidates, not for every vector, and still gives the answer the old path gave.

## Why no vec1 virtual table
vec1 is a virtual table that keeps its own copy of every vector in shadow tables (`%_base`); for an untrained table its
search is the plain SQL `SELECT *, vec1_cos_distance(?, vector) AS d FROM base ... ORDER BY d LIMIT k`. That copy would be
a second store of every vector to keep in step with `chunks`. The same exact scan is run here over `chunks.vec` directly,
through the scalar function vec1 registers on every connection.

## What vec1_cos_distance does (sqlite ext/vec1/vec1.c, vec1DistanceFuncCos and vec1CosDist)
- Both arguments must be BLOBs of the same byte length, a multiple of 4: float32 in machine byte order (little-endian on
  the wasm build, so the raw little-endian `chunks.vec` reads the same on every host). Otherwise it raises the SQL error
  `vec1_cos_distance: bad arguments`, which fails the whole statement: one row of another length would fail every
  search. So the SQL keeps only rows with `length(vec) = 4 x len(query)` (WHERE runs before the result column is
  computed); a row of another length is never a hit, as `vector.Nearest` treats one ("near nothing").
- It returns 1 - dot/sqrt(|a|^2 |b|^2), the cosine distance; a zero vector on either side gives 1 (orthogonal). A hit's
  Score is 1 - d, at most 1 (a d rounded below 0 counts as 0): the cosine, the scale chromem's similarity has (chromem
  keeps unit vectors and returns their dot).

## Invariants
- `chunks` is created by the writer on every open, additively (CREATE ... IF NOT EXISTS in migrate), so every reader
  finds the table; an older binary never names it.
- The order of candidates is total and repeatable: distance ascending, then the lower parent_id. A wider ask for the
  same query therefore starts with the narrower answer (no concurrent write between them), so a page loop can read only
  the new ones. A write between two asks can shift that prefix; the loop skips an id it has already read, and add keeps
  the first hit of each (project, key): a revision written between two pages (the old row live in one page, the new
  row live in the next) is not taken twice.
- One candidate function (`nearest`) serves every member of the class "ask every vector, then read every id live":
  KVSearch, kvNearByMeaning, kvScoreByMeaning (through kvCandidates) and vectorList.
- The source (chunks or chromem) is decided once per search by one function (`fromChunks`, the coverage rule above) and
  passed down: every page of one kv_search reads the same source, never chunks for one page and chromem for the next.
- The chromem path is taken as a whole: every kv vector (`Query(Count)`), so `all` is true and the page loop runs once
  over every hit, which is the old KVSearch step for step.

## PROMISE
- `Store.NearChunks(NearChunksIn{Kind, Query, K})`: at most K chunks of Kind, by cosine high to low, ties by the lower
  parent_id; K <= 0 or an empty query: no hits, no error; a query that is not 1024 floats: refused, naming its length.
  Reads on the reader pool.
- `Store.HasChunks(ctx, kind)`: whether chunks holds a vector of kind (an index seek on chunks_kind_parent).
- `Store.ChunksCover(ChunksCoverIn{Kind, Dim})`: N, the chunks of Kind of Dim floats, and Missing, whether a recorded
  vector (kv_vec rid, embedded exchange) has no chunk of Dim floats; two index walks on the reader pool: the coverage rule's measure.
- Writes: chunks has one writer, `putChunks` in store/chunks.go (docs/vectors.md): called in the transaction that marks
  a row embedded (`MarkEmbedded`, `KVMarkEmbedded`) and by `CopyChunks` (doctor --fix, and the tests that fill chunks);
  it refuses any vector that is not 1024 float32.
- KVSearch answers what the old path answered (every vector ranked, then the live filter, own and global notes first up
  to the limit, a used project's filling what is left) while it reads the live notes of only a prefix of the ranking,
  up to the order of ties: chromem orders vectors at the same distance in no stable order (it can change from one call
  to the next), chunks by the lower parent_id, so where two candidates tie the two paths may pick or order them apart.
- kv near, kv rank and the exchange search take their candidates from chunks when chunks covers that kind (the coverage
  rule above, at the query's length), with the same filters after as before. While chunks covers less than the chromem
  index, chromem answers exactly as before. Near and rank refuse before the embed only when neither KVVec nor any kv chunk exists.

## DEFERRED
- Vectors only for live kv rows: docs/vectors.md. (Filling chunks is done: the embed path and doctor --fix.)
- kv near and kv rank still read every kv vector's id live (their filters are prefixes and scopes KVLatestWith does not
  take): a page loop for them is a later step, measured first.
- Each page re-runs the exact scan (every chunk of the kind is read again): at most three scans per kv_search (first
  page, x4, every vector). A trained vec1 index or a scan that returns more per call is for when it is the cost.

## The page size and the widening
First page: max(limit x 50, 500) candidates. 500 ids is one KVLatestWith batch (its statements bind 500 ids), the unit of
its cost (~15 ms on the measured store: 612 ms / 42 batches). On that store (a few projects, several revisions of each note) about one vector in
40 is a live note in a given project's scope, so 50 per wanted hit expects about 1.25 x the limit on the first page.
Widening: x4 once (500, then 2000); a second page still short asks every vector at once, so a search pays at most three
scans. A project whose own and global notes are fewer than the limit (a used project's notes fill it) never fills own,
so x4 on every page would pay a scan per widening up to the store's size (500, 2000, 8000, ...); after two pages the
rest of the ranking is read in one ask. Each live read takes only the ids not read before.

## The code, line by line

### store/chunks.go
- NearChunks: when K <= 0 or len(Query) == 0, return no hits; encode the query with vector.Encode (a length other than
  1024 is refused, the error names it). Bind the query blob, Kind, the blob's length and K into
  `SELECT parent_id, vec1_cos_distance(vec, ?) AS d FROM chunks WHERE kind = ? AND length(vec) = ? ORDER BY d, parent_id
  LIMIT ?` on s.r; for each row append ChunkHit{ParentID, Score: float32(1 - max(d, 0))}; return the rows' error.
- HasChunks: `SELECT EXISTS(SELECT 1 FROM chunks WHERE kind = ?)` on s.r; true when it is 1.
- ChunksCover: N = `SELECT count(*) FROM chunks WHERE kind = ? AND length(vec) = 4*Dim`; Missing = EXISTS a row of the
  recorded set (`SELECT rid AS id FROM kv_vec`, or exchanges with embedded_sha <> '') with NOT EXISTS a chunk of the kind,
  that parent_id and length 4*Dim; both on s.r.
- migrate: chunksMissing (sqlite_master holds chunks and chunks_kind_parent?) looked at without the lock; when anything
  is missing, in the IMMEDIATE transaction: Exec chunksSchema if chunks is still missing, then the column checks as before.

### search/candidates.go
- allVectors = the largest int: "every vector there is".
- fromChunks(kind, idx, dim): false when Store is nil or dim <= 0; when dim is not vector.Dim: an error naming dim when idx
  is nil, else false (chromem answers); else c = ChunksCover(kind, dim) (an error returns it); false when c.N == 0; true
  when idx is nil; else true only when not c.Missing and c.N >= idx.Count().
- nearest(in): chunks = fromChunks(kind, idx) (an error returns it), then nearestFrom(in, chunks): the one-ask search.
- nearestFrom(in, chunks): when chunks: NearChunks(kind, q, k), each hit as vector.Hit{ID: ParentID, Score}; all is
  len(hits) < k (fewer than asked: there are no more). Else: no chromem index -> the error "no vectors yet: chunks
  holds none of kind <kind> and the vector index is not open (the server writes vectors as it embeds; run chatlog
  doctor)" (what is missing and what to do); else idx.Query(q, fallback) (Query takes at most Count), and all is
  fallback >= idx.Count().
- kvChunks = fromChunks(kv, KVVec). kvCandidates(q, k, chunks): nearestFrom over kind kv with KVVec, fallback
  allVectors (the old ask: every kv vector).
- kvFirstPage(limit) = max(limit x 50, 500), or allVectors when limit > allVectors / 50. widen(k) = k x 4, or allVectors
  when k > allVectors / 4.
- kvTake.add(page, live, limit), pure: for each hit of page in order: a hit with no live row, or whose (project, key)
  was taken before, is dropped; a live row marked Used goes to used; else a live row goes to own while len(own) <
  limit; a row taken is marked by its (project, key). kvTake.answer(limit): own (a non-nil empty slice when none) then
  the first max(0, limit - len(own)) of used: a limit <= 0 answers empty.
- kvSearch(in): chunks = kvChunks, once; then kvPages(in, ask) where ask(k) = kvCandidates(q, k, chunks).
- kvPages(in, ask), the outer loop: k starts at in.page (kvPageMin when in.page <= 0); seen is a set of ids. Each turn:
  ask(k); the page is the
  candidates whose id is not in seen, in order (each added to seen); when the page is not empty, KVLatestWith(project,
  page ids, prefix, withDeleted) and add the page. Stop and answer when len(own) >= limit (the rest of the ranking can
  only add used notes, and none of them is taken once own is full), or all (every vector was seen), or the page is
  empty (the ask did not grow). Else k = widen(k) after the first turn, allVectors after the second (at most three asks).
- KVSearch: as before up to the embed; then kvSearch with the page kvFirstPage(limit).
- kvNearByMeaning, kvScoreByMeaning: no embedder -> "no embedder or vector index configured"; chunks = kvChunks (an
  error returns it); not chunks and no KVVec -> the same error (chunks alone is a vector index); kvCandidates(q,
  allVectors, chunks) in place of KVVec.Query(q, Count); the rest unchanged.
- vectorList: nearest over kind exchange with Vec (nearest decides by fromChunks(exchange, Vec)), k and fallback
  vectorFetch; the rest unchanged.

## Why the answer equals the old one
The old path ranked every vector, read every hit live, then walked the ranking: own and global hits into out until the
limit, used hits into used, answer out + used[:limit - len(out)]. kvSearch walks a prefix of the same ranking with the
same step. If own reaches the limit inside the prefix, it holds the same first `limit` own hits as the old walk, and the
old answer took no used hit (limit - len(out) = 0). Otherwise the loop ends only when every vector was seen: the whole
walk. Tested by TestKVSearchFromChunksAnswersAsTheOldPath (candidates_test.go): a store where the nearest vectors are old
revisions, another project's notes and a used project's, so a first page of 2 holds no own hit (the test checks that);
the answers from chunks (page 2, and the default page) and from the chromem path equal the old algorithm's (copied into
the test) for several limits and a prefix.

Ties are the one difference: chromem's order among vectors at the same distance is unstable (the adversary saw it
change from call to call), while chunks puts the lower parent_id first. The answer equals the old one up to chromem's
tie order; a test that compares the two paths gives its vectors distinct distances.
