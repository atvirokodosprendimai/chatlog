# A deleted project note never hides a live global one (words, written before the code)

Part C of the chatlog PR "tunnel". Known bug: known/hookon-deleted-project-shadows-global-0028 (a DELETED project
hook/on/<ev>/<name> still hid global/hook/on/<ev>/<name> of the same name, so the global note never fired).

## Intent and contract (option A, predicted for the owner; decided at the PR)

A read for a project merges its own notes over the global ones. A deletion in a project now means "this project has no
note of its own here", so the global note shows again. To mute a global note a project writes its OWN live value (for a
hook note the value `off`). The same holds for links: a project's deleted copy of a link never hides a live global link.

## Invariants

- One rule at every merge site: for a key (or a link (s, p, o)) held both by the project and globally, the project's
  row wins only while its LAST row is live; when its last row is a delete and the global last row is live, the global
  row is read.
- When neither last row is live (both deleted, or the project deleted and no global row), nothing is read; a read with
  with_deleted returns the project's deleted row (as before), at the last value it had.
- The scope sets do not change (`project IN (?, '')`, kvScope's `k.project = ?` arm): only which row wins changes.
- "*" (every project) and a global/ prefix (global only) are unchanged: no merge happens there.

## The PROMISE (what a caller may believe on success)

After a project deletes its own copy of a key, every merged read from that project (kv_read / KVRead, kv_search by
words KVFind and by meaning KVLatest, KVHeads, the hook rag) returns the global note if it is live; KVLink accepts that
key as a subject; KVEdges / KVLinkedTo / KVSupersededBy from the project show a live global link whose project copy was
deleted. A project's own LIVE value still wins over the global one.

## DEFERRED on purpose

- A project can no longer mute a global LINK in its scope (a link has no value to write "off"); to drop it, delete it
  under global/ (for everyone) or leave it.
- (was deferred, now done after review) kvScope with with_deleted: the `k.project = ?` arm drops the project's row when
  the project's last row of the key is a delete and a live global last row exists, so kv_search with_deleted answers
  as kv_read with_deleted does: the global live row only.
- The "is this link new" check in kvLink (kvlink.go:248) looks at the project's own rows only; it is not a merged read.
- README.md and docs/ (the contract text): main writes them last.

## The four merge sites, before and after

1. kvLast (kv.go, every KVRead/KVReadFull): before, the project's last row won whenever it existed, a delete included;
   after, it wins only when live, a project delete falls through to a live global row, and with_deleted returns the
   project's deleted row only when no live global row exists.
2. kvScope (kv.go, kvLatest/KVLatestWith -> kv_search, KVHeads, KVFind -> the hook rag): before, a global row was hidden
   when the project had EVER written the key; after, only when the project's LAST row of the key is live.
3. liveKey (kvlink.go, KVLink's subject check): before, the project's last row decided even when deleted; after, a
   deleted project row falls through to the global row.
4. liveBy and liveLinks' pick (kvlink.go, a link's kept by and every link read): before, a project's deleted link row
   muted a live global link; after, it falls through to the global link (liveBy reads its by; liveLinks shows it).

Other places searched (`git grep -n "o.project <> ''\|project IN (?, '')\|NOT EXISTS" internal`): kvfind.go:90
(`NOT EXISTS` a later row of the same key in the same project: "last value", not a merge); KVHas (one exact scope);
KVRowsSince (one exact scope); search/kvrank.go rankScopes/named (merges what kvLast/kvLatest return, so it follows them);
the rest are CREATE ... IF NOT EXISTS.

## The code in plain words

### kvLast pick (a row l of `last`, joined to its kv row k; default case: a project read)
- A project row (l.project <> '') is picked when k.deleted = 0 (it is live), or when no global last row of the key
  (o.project = '', joined to its kv row ok) has ok.deleted = 0.
- A global row (l.project = '') is picked when no project last row of the key exists whose ok.deleted = 0, and, when
  this global row k is itself deleted, no project last row exists at all (then the project's deleted row is the one).
  In SQL: NOT EXISTS a project last row o of the key with (ok.deleted = 0 OR k.deleted = 1).
- Cases: project live -> project. Project deleted, global live -> global. Project deleted, global deleted -> project
  (with_deleted only). Project deleted, no global -> project (with_deleted only). Only global -> global. The live filter
  (k.deleted = 0 unless with_deleted) applies after, as before.

### kvScope (a row k; project read)
- k.project = ? AND NOT (the project's last row of k's key is a delete AND the global last row of the key is live):
  a project row passes unless the project deleted the key and a live global note stands in for it. Without
  with_deleted the project's row read is already its last live row, so this only bites with with_deleted.
  Both "last row" tests compare a row's rid with max(rid) of (key, project); the second test uses k.project, not a
  second `?`, so the arm keeps its shape for another agent's `OR k.project IN (...)`.
- or k.project = '' and NOT EXISTS a row o of the same key in the project whose rid is the max rid of that key in that
  project and whose deleted = 0.

### The index kv_key_project ON kv(key, project, rid)
- Every new "last row of (key, project)" test is `max(rid) WHERE key = ? AND project = ?`. With only kv_key(key, rid)
  SQLite walks every row of the key in every project and filters project; with (key, project, rid) the max is one seek
  to the end of the (key, project) range. It is created after migrate, not in `schema`: a file from before the project
  column would fail `CREATE INDEX` on a missing column before migrate adds it. `IF NOT EXISTS` makes it a no-op on a
  file that has it, so an up-to-date open still does not wait for the write lock.

### liveKey(col, key)
- For col, then (when col is a project) the global scope: read the scope's last row of the key.
- No row: try the next scope. An error other than no rows: return it. A live row (deleted = 0): true.
- A deleted row: try the next scope (was: return false). After all scopes: false.

### liveBy(col, link)
- Same walk: no row or a deleted row -> next scope (a deleted row was: return ""); a live row -> its by; after all: "".

### liveLinks pick (rows already filtered k.deleted = 0)
- A project row is picked; a global row is picked when NOT EXISTS a project last row o of the same (s, p, o), joined to
  its kv_link row ok, with ok.deleted = 0 (was: any project last row, a delete included).
