# Vectors: SQLite is their source of truth

Up: index.md

Every vector chatlog makes (one per exchange, one per kv note row) is kept in the SQLite file, in the table `chunks`. The
search index in memory is built from that table at start; it is an export, never the only copy. The backup of chatlog is
the one `chatlog.db` file.

## The table

```
chunks(id INTEGER PRIMARY KEY, parent_id INTEGER NOT NULL, kind TEXT NOT NULL, vec BLOB NOT NULL)
UNIQUE (kind, parent_id)
```

- `kind` names the collection: `exchange` (parent_id = `exchanges.id`) or `kv` (parent_id = `kv.rid`).
- `vec` is the vector as raw little-endian float32, 4 bytes a float, nothing else: 1024 floats = 4 KiB for bge-m3.
  `vector.Encode` and `vector.Decode` are the one pair every path uses. A vector is refused, named by its parent_id, when
  it is empty, when its blob is not a whole number of floats, or when its length differs from the vectors of its kind
  already in the table (the first one written fixes the kind's length; no length is a constant in code, so any embedder
  works, one model per kind).
- The table is created by the same `CREATE TABLE IF NOT EXISTS` every open runs, like every other table: an older binary
  opens the file and never reads it. No other table or column changes.
- Its one writer is the store's writer pool. The server writes a vector in the same transaction that marks its row
  embedded (`MarkEmbedded`, `KVMarkEmbedded`); `chatlog doctor --fix` writes the copied ones; `chatlog forget` deletes an
  exchange's vector in the transaction that deletes the exchange.

## Moving the old vectors: `chatlog doctor --fix`

Until this version the vectors lived only in chromem-go's persistent directories (`vectors/` for exchanges,
`kv-vectors/` for notes; one gob file per vector). `chatlog doctor --fix` copies them once:

1. Refused while a server answers on the socket, as `chatlog forget` is: the store has one writer.
2. Each directory is read file by file (the gob files are decoded, never written, never removed). Each vector goes into
   `chunks` with `INSERT OR IGNORE`, 500 to a transaction: a vector the server already wrote there is kept, a repeat
   writes nothing.
3. After the copy every chromem id is looked up in `chunks`. Printed per kind: `chromem N, chunks M, copied K, missing X`.
   When X is 0 the meta row `vectors_sqlite/<kind>` records N; otherwise the exit is non-zero and nothing is recorded.
4. The chromem directories stay as they were: an older binary still starts on them (rollback = install the older binary).

## The server and every reader

- At start, per kind: when `vectors_sqlite/<kind>` is recorded, the index is the rows of `chunks` alone. When it is not
  (a data dir the fix has not run on), the chromem directory is read first, read-only, and the rows of `chunks` over it,
  so a vector written by this version before the fix is served too. No gob file is written any more.
- `chatlog doctor` (without `--fix`) prints WARN `vectors not in SQLite: run chatlog doctor --fix` for a kind whose
  chromem directory holds vectors and whose `vectors_sqlite/<kind>` is not recorded.
- `chatlog kv autolink --similar` reads the notes' vectors the same way, beside a running server.

## PROMISE

- After `chatlog doctor --fix` exits 0: every vector of each chromem directory is a row of `chunks`, of its kind and
  parent id, byte-equal after `Decode` to what chromem held; a second run copies 0 and exits 0.
- After a restart of the server on that file: search by meaning answers from the same vectors as before the fix (the
  same ids, the same scores), and every vector made since is in `chunks` before its row reads as embedded.
- Deleting `vectors/` and `kv-vectors/` after a fix loses nothing.

## DEFERRED

- Vectors only for live kv rows: today every row of a note (each older value too) keeps its vector (26461 vectors for
  about 5000 live keys on one store). Not changed here; the table makes it a `DELETE` later.
- The 5 s semantic kv search: the candidate is reading every vector, then every row of them; not measured or changed here.
- kv_search with several queries.
- Removing the chromem directories, and the legacy read, after the two-release window.
