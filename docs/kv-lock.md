# kv deletes that keep the tree: parents and locked prefixes

Up: index.md

Why: kv is the memory every session and agent shares. A delete is soft (the history keeps the row), but a delete of a key
that heads a tree (`island/x`, a hook note with its parameters, a node with its body and links) silently cuts what other
notes and walks point to, and a bulk writer (a generated index, a sweep) can delete what it means to keep. So keys are
semi-immutable by default, and a prefix can be locked to append-only. Written before the code; the tests named in each
part check it. No new table: a lock is an ordinary kv note.

## 1. A key with live children is not deleted

- A `del` of key K is refused while some live key `K/...` stays in the same scope after the write: the scope K is
  written to (a `global/` key: the global notes; any other: the project's own notes, never the global ones and never a
  project the reader uses). A child whose last row is a delete does not count.
- A child that the SAME write also deletes does not count: one write that deletes a whole tree (`del [hook/on/x,
  hook/on/x/action, hook/on/x/tool]`) passes. A write that would leave a child behind is refused. (The owner may still
  pick the stricter reading, leaves first in one write and the parent in a later one; see DEFERRED.)
- A key the SAME write sets or counts (`inc`/`dec`) under K is a live child after it: `set a/new` beside `del a` is
  refused.
- The refusal names up to 3 of the children that stay, sorted, as the caller spells keys (with `global/` for a global
  key), then the count when there are more.

## 2. A locked prefix refuses every delete

- A note `lock/<p>` whose value is exactly `append` locks the prefix `<p>`: the key `<p>` itself and every key under
  `<p>/`. Its value is `append` or it locks nothing.
- Where the lock note lives says what it covers:
  - a global note (`global/lock/<p>`, what `chatlog kv lock` writes by default) covers `<p>` in every project: the lock
    `global/lock/island` covers `island/...` of each project; to lock the global notes, `<p>` starts with `global/`:
    `global/lock/global` locks every global note, `global/lock/global/rule` the global `rule/` notes;
  - a project's own note (`lock/<p>`, `chatlog kv lock --project P`) covers `<p>` among that project's own keys only.
- Under a lock `set` (a new row; old rows never change) and `inc`/`dec` pass; `del` is refused, naming the lock key and
  the CLI command that removes it. A lock the same write sets to `append` holds that write's dels as one already live.
- The lock notes themselves are never locked (a lock on `lock/...` or `global/lock/...` is refused by the CLI and read as
  nothing by the store): removing a lock is a delete of its note, and that is the CLI's. A lock note takes no `expires`
  (refused: it would go stale and be swept), and a project key is never one of the global notes (a project key named
  exactly `global` is not under `global/lock/global`).

## 3. Who changes a lock

```
chatlog kv lock PREFIX [--project P]      # writes global/lock/<p> = append (or lock/<p> in P); PREFIX island/ or island
chatlog kv unlock PREFIX [--project P]    # deletes that note (soft: the history keeps it)
```

- `kv lock` prints `locked <p>: <lock key> = append`, or `<p> is already locked (<lock key>)` and writes nothing.
- `kv unlock` prints `unlocked <p> (<lock key> deleted; its history stays)`; a prefix with no live lock is an error:
  `<p> is not locked: no <lock key> = append`. An unlock is a delete like any other: refused while the lock note has a
  live child (a lock on `island` with one on `island/x` beside it: unlock `island/x` first, or both in turn).
- The MCP tool `kv_write` never removes a lock: a `del` of a key `lock/...` or `global/lock/...`, and a `set` of one to
  anything but `append`, is refused before the write, naming the CLI command. A `set` to `append` (adding a lock)
  passes. The CLI writes through the server's socket like `chatlog kv inc`: the server stays the one writer of kv.

## 4. Hook notes

Turning a `hook/on/<event>/<name>` note off is `set: {"hook/on/<event>/<name>": "off"}`: a set, never refused by this.
A delete of such a note while its parameters (`.../action`, `.../tool`) stay is refused like any parent; delete the whole
note with its parameters in one write, or set it off. The never-locked-out rule of docs/hooks.md holds for the hook gates;
a lock on `hook/` still refuses the delete, and `set off` still passes.

## 5. chatlog kv sweep

The sweep soft-deletes stale notes; it asks the store first which of them a delete would refuse (a lock, a live child
left behind, or a lock note itself; the children the same sweep deletes do not count), leaves those out, and says how
many: `swept N global: n [abc1234]: n skipped M held (a lock or live children)` (the `skipped` part only when M > 0;
`dry` for a dry run). When its write is still refused as held (a child or a lock came after the question), it asks again
once and writes the rest. A sweep never fails on a held key, and N counts only what was written.

## Refusal texts (exact)

The store (every caller: MCP, CLI, hooks, sweep), one error for the whole write, wrapping `store.ErrRefused` and
`store.ErrHeld`, each held key named in key order:

```
refused: held, nothing written: del "island/x": it heads 2 live key(s) left after this write: island/x/a, island/x/b; delete them in the same write or first, or keep it
refused: held, nothing written: del "island/x": under lock "global/lock/island" (append-only: set, inc and dec pass, del does not); remove the lock with: chatlog kv unlock island
```

Several held keys are joined with `; `. More than 3 children: the 3 first, then `, ... (N in all)`. A project lock names
its unlock as `chatlog kv unlock --project <project> <p>`. A key that is both under a lock and a parent is named for the
lock only.

The MCP server, before the write:

```
kv_write: del "global/lock/island": a lock is removed only through the CLI: chatlog kv unlock island
kv_write: set "global/lock/island": a lock key holds only "append", got "off"; remove a lock through the CLI: chatlog kv unlock island
```

## PROMISE

- After a refused write: nothing of it landed (no set, no del, no inc), and every held key is named with why.
- After an accepted write that deleted K: no live key `K/...` is left in K's scope, and K was under no lock, both checked
  inside the write's own transaction (`BEGIN IMMEDIATE`), so a child written or a lock set by another writer at the same
  moment is seen either before (refused) or after (the write came first).
- While `lock/<p>` = `append` is live, no key under `<p>` in its cover can be deleted by any caller of the store.

## DEFERRED / NOT PROMISED

- A lock refuses only `del`. A `set` still replaces the head (and a `body ""` drops a body): the old rows stay in the
  history, so nothing is lost, but a locked key's current value can change.
- The socket API (`POST /kv/write`) accepts a lock change from any local caller: the refusal of section 3 is the MCP
  tool's. A local process with the socket is trusted like the CLI.
- Children are keys, not links: a note that only `kv_link`s point to is not a parent; link edges are not checked.
- The whole-tree delete of section 1 is the predicted reading of the owner's rule; the owner has not picked it yet.
- The old notes: nothing already deleted is brought back; the rule acts on new writes only.
- No warning release: a del that was accepted before is refused from this version on, as the owner decided. A binary
  older than this one opens the same store (no schema change) and does not know locks: a rollback drops the guard.
