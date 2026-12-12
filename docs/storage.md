# Storage: one SQLite driver, its extensions, vectors in SQLite
Up: index.md

## Intent
chatlog keeps its state in one SQLite file. Every connection to it (and to the files chatlog only reads: an AAM
memory, a Hermes state.db) is opened by `internal/sqldb.Open`: the driver `github.com/ncruces/go-sqlite3` with the
upstream `github.com/ncruces/go-sqlite3-wasm/v6` build (never a private fork: chatlog is a public project), and an init
callback that registers the FTS5 and vec1 extensions on each new connection. Without that callback a connection of the
same driver answers `no such module: fts5`.

Embeddings live in SQLite: the `chunks` table is their source of truth, one row per vector (the code's copy of the DDL,
the one that runs, is `chunksSchema` in internal/store/migrate.go):

    CREATE TABLE IF NOT EXISTS chunks(id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL, kind TEXT NOT NULL, vec BLOB NOT NULL);
    CREATE UNIQUE INDEX IF NOT EXISTS chunks_kind_parent ON chunks(kind, parent_id);

`kind` is `exchange` or `kv`; `parent_id` the exchange id or the kv row id; `vec` raw little-endian float32, 1024 x 4 =
4 KiB (bge-m3). The table is added the way migrate adds things: additive, an older binary never names it. Any other
vector index (the chromem files today) is an export of it.

A vector search reads `chunks` through vec1's scalar `vec1_cos_distance(blob, blob)`: an exact scan, the same SQL vec1
itself runs for a table with no trained index (`SELECT ..., vec1_cos_distance(?, vector) AS d ... ORDER BY d LIMIT k`).
A vec1 virtual table is not used: it keeps its own copy of every vector in shadow tables, a second copy to keep in step.

## Measured before (2026-12-11, dc-ocr2, chatlog @ee35ac05 on modernc)
Scratch store: 524 real note heads x 8 projects x 5 revisions = 20960 kv rows, every row embedded by bge-m3 through
the real embedder; 4192 live keys. Medians of 10 queries (project p03):

| step of KVSearch | median |
|---|---|
| embed the query | 12 ms |
| chromem `Query(..., Count())` over every vector | 49 ms |
| `KVLatestWith` over all 20960 hit ids | 612 ms |
| KVSearch total | 707 ms |

The live read is 87% of it: 42 batches of 500 ids, each statement evaluating `latestLive` (a GROUP BY over the kv table)
again into temporary b-trees (CPU profile: 75% in SQLite's VDBE, 21% b-tree inserts). The same shape on a slower machine
with 26461 vectors is the 5-6 s seen on a real store. kvnear.go and kvrank.go ask every vector the same way.

## Measured after (2026-12-11, dc-ocr2, the same store, chunks filled from the same vectors)
| | before | after |
|---|---|---|
| KVSearch (embed, candidates, live read), median of 10 | 707 ms | 206 ms |
| kv_search through the server's socket, median of 10 | 728 ms | 209 ms |
| top 5 keys of the 10 queries, same as before | | 10 of 10 |
| KVSearch on the chromem fallback (no chunks) | 707 ms | 853 ms |

The remaining cost is the exact scan itself (page reads, then vec1_cos_distance over 20960 x 4 KiB) and the coverage
check (about 60 ms: two index walks per search). The fallback is slower than before: the same KVLatestWith over every
id takes 785 ms on this driver against 612 ms on modernc, so a store keeps the old cost, a fifth higher, until its
chunks cover its vectors.

## PROMISE
- `sqldb.Open(OpenIn)`: every connection of the pool knows fts5 and vec1 and carries the pragmas asked (busy_timeout,
  journal_mode, synchronous, query_only, mode=ro, immutable); transactions are deferred unless `TxLock` names
  another mode; foreign keys stay off, as before. No other non-test file opens SQLite or imports a driver
  (TestOnlySqldbOpensSQLite).
- A file written by the previous driver opens and reads the same: notes, deletes, links, kv_fts, the exchanges' fts
  (TestAFileWrittenByThePreviousDriverReadsTheSame); the release binary reads what this build writes (rollback_test.go).
- `Store.NearChunks(NearChunksIn{Kind, Query, K})`: the K chunks of that kind nearest the query by cosine, high to
  low, ties by the lower parent_id; the same order and cosine (within 1e-4) as the pure scan `vector.Nearest`.
- kv_search, the near and rank searches and the exchange search take their candidates from `NearChunks` when chunks
  covers the kind, at the query's length: no chromem index is open and chunks holds the kind; or every vector chatlog
  recorded (a kv row in kv_vec, an exchange with an embedded_sha) has a chunk of that length and those chunks are at
  least as many as the chromem index's vectors (`Store.ChunksCover`). The choice is made once per search. While chunks
  covers less (filled in part, rows of no note, another model's length), the chromem path answers exactly as before, so
  no note with only a chromem vector is lost; the answer equals the old path up to chromem's tie order. kv_search reads
  the live filter (`KVLatestWith`) only for the candidates it pages through: at most three asks (a first page, x4,
  then every vector), one hit per key.
- `Store.Forget` deletes the chunks of the exchanges it removes, in the same transaction.

## DEFERRED
- (Done in the joined branch: doctor --fix copies the chromem vectors into chunks, and the embed path writes them.)
- Vectors only for live kv rows (old revisions keep theirs).
- (Done in task/kvmq: kv_search with several queries, kv-cas.md section 6.)
- A trained vec1 index (IVF/PQ): the exact scan is measured first; an index only when the scan is the cost.
- kv near and kv rank still read every candidate id live (their prefix and scope filters do not fit a paged read).
- The chromem fallback is about a fifth slower on this driver (measured above) until chunks covers a store.
- chunks has one writer, `putChunks` (vectors.md); every vector is 1024 float32, and a query of another length never
  reads chunks.
