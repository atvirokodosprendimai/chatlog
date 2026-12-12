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
The statement itself is `chunksSchema` in internal/store/migrate.go, the one place it is written; migrate adds it to a file
that lacks it, in its own transaction.

- `kind` names the collection: `exchange` (parent_id = `exchanges.id`) or `kv` (parent_id = `kv.rid`).
- `vec` is the vector as raw little-endian float32, 4 bytes a float, nothing else. chatlog's embedder is always bge-m3, so
  every vector is exactly 1024 floats, a 4096-byte blob: one constant, `vector.Dim`, checked by `vector.Encode` and
  `vector.Decode` (the one pair every path uses), by the store's write and by `chatlog doctor --fix`. A vector of any other
  length is refused, named by its kind and parent_id.
- The table is created by the same `CREATE TABLE IF NOT EXISTS` every open runs, like every other table: an older binary
  opens the file and never reads it. No other table or column changes.
- Its one writer is the store's writer pool. The server writes a vector in the same transaction that marks its row
  embedded (`MarkEmbedded`, `KVMarkEmbedded`), and only for a row that transaction marks: an exchange whose text changed
  or that was deleted while its vector was made gets none, and stays pending. An item without a vector is refused, so a
  row never reads as embedded without one. `chatlog doctor --fix` writes the copied ones; `chatlog forget` deletes an
  exchange's vector in the transaction that deletes the exchange. `doctor --fix` and `forget` hold the server's lock
  while they write, so a server started meanwhile exits instead of writing beside them.

## Moving the old vectors: `chatlog doctor --fix`

Until this version the vectors lived only in chromem-go's persistent directories (`vectors/` for exchanges,
`kv-vectors/` for notes; one gob file per vector). `chatlog doctor --fix` copies them once:

1. Refused while a server answers on the socket or holds the data dir's lock, as `chatlog forget` is: the store has one
   writer. The lock is held to the end of the copy.
2. Each directory is read file by file (the gob files are decoded, never written, never removed). A file that does not
   decode, an id that is not plain decimal (`007` would fold into `7`), vector files with no collection metadata or under
   a collection name chatlog never wrote: each is an error naming the file or directory, never a skip. Each vector goes
   into `chunks` with `INSERT OR IGNORE`, 500 to a transaction: a vector the server already wrote there is kept (it is
   newer), a repeat writes nothing.
3. After each batch its own ids are looked up in `chunks`, in the batch's transaction. Printed per kind, also when the
   kind failed part way: `chromem N, chunks M, copied K, missing X` (M may exceed N: rows the server wrote since). A kind
   is recorded (meta row `vectors_sqlite/<kind>` = N) only when its copy ran to the end with X = 0; otherwise the exit is
   non-zero, the kind is named, and the server keeps reading its chromem directory. The other kind still has its turn.
4. The chromem directories stay as they were.

## The server and every reader

- At start, per kind: when `vectors_sqlite/<kind>` is recorded, the index is the rows of `chunks` alone, and the chromem
  directory's files are only counted: more than the copy recorded (an older binary ran after the copy) is a WARN in the
  server log naming `chatlog doctor --fix`. When it is not recorded (a data dir the fix has not run on), the chromem
  directory is read first, read-only, and the rows of `chunks` over it, so a vector written by this version before the
  fix is served too. No gob file is written any more. The load line gives each index's size and its sources.
- `chatlog doctor` (without `--fix`) prints WARN `vectors not in SQLite: run chatlog doctor --fix` for a kind whose
  chromem directory holds vectors and whose `vectors_sqlite/<kind>` is not recorded, or holds more than it records.
  A WARN makes doctor exit non-zero, as every WARN does.
- `chatlog kv autolink --similar` reads the notes' vectors the same way, beside a running server.

## Rollback

Installing the older binary again works: it reads its chromem directories, which were never changed. What it does not
see: every vector this version made, which lives only in `chunks`, and its rows read as embedded, so the older binary
does not make them again; they are found by words, not by meaning, until this version runs again. Vectors the older
binary makes meanwhile go to its chromem directories; after upgrading again, the server log and `chatlog doctor` say so,
and `chatlog doctor --fix` copies them.

## PROMISE

- After `chatlog doctor --fix` exits 0: every vector of each chromem directory has a row of `chunks`, of its kind and
  parent id: the chromem vector itself, bit-equal after `Decode`, or one the server wrote for that row later; a second
  run copies 0 and exits 0.
- After a restart of the server on that file: search by meaning answers from the same vectors as before the fix (the
  same ids, the same scores), and every vector made since is in `chunks` before its row reads as embedded.
- Deleting `vectors/` and `kv-vectors/` after a fix loses nothing.

## DEFERRED

- Vectors only for live kv rows: today every row of a note (each older value too) keeps its vector (26461 vectors for
  about 5000 live keys on one store). Not changed here; the table makes it a `DELETE` later.
- The 5 s semantic kv search: the candidate is reading every vector, then every row of them; not measured or changed here.
- (Done in task/kvmq: kv_search with several queries, kv-cas.md section 6.)
- Removing the chromem directories, and the legacy read, after the two-release window.
- Vectors of forgotten exchanges: `forget` deletes the exchange first and its vectors in the chromem directory after; if
  that second step fails, a later `doctor --fix` copies those vectors as rows with no exchange (served by nothing, but an
  exchange id can be reused). Copying only ids that still have a row needs the store's rows at copy time; not done here.
- A vector added to the index in memory after its row was committed: if that add fails, the row is searched by meaning
  only after the next start.
