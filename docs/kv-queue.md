# Design: a kv prefix as a queue, a task list and a pub/sub log
Up: index.md

Decision: a kv prefix as a queue is itself a task list whose items can be marked done; fifo, lifo, push and pop
as methods on the prefix; pub/sub beside it on the same log; then a notify that something new is there. Written before the code.

## Why
Four conventions are the same thing written by hand with kv_write: `todo/<name>/NN` (`[ ]`/`[x]` steps), `task/open/` -> `task/done/`,
`on/<event>/<ver>/NN`, `waits/m/*`. None has an atomic take (two agents take one item), none a guaranteed order, none a count.
One primitive does it: items appended under a prefix, read by two kinds of reader.

## Shape (one writer, a log, cursors)
- The log is plain kv notes, one per item, rewritten in place as its state moves: item `<prefix>/<seq>`, seq zero-padded to 6 digits so kv order is seq order. A reader without this
  tool still reads it with kv_read.
- Item head, one line, the `todo/` form a cockpit already reads:
  `[ ] <item>` open; `[~] <item> | claimed by=<who> at=<time>`; `[x] <item> | done by=<who> at=<time>[ note=<note>]`.
  A body pushed with the item stays with it through every change of state.
- Cursor of a subscriber: `<prefix>/cursor-<name>` = `seq=<n> at=<time>`.
- All writes go through the server's one kv writer (KVWritePlan) with its conditions: `if_absent` on a pushed key, `if_value` on the
  head being changed. A lost race is a refusal of that condition; the op reads again and tries the next pick, at most 8 times.

## Invariants
1. A seq is never reused: the next seq is one past the largest seq ever written under the prefix, deleted (archived) items included.
2. A claim is atomic: two claimers never get the same item (the write carries `if_value` = the open head it read).
3. done never deletes: the item stays, marked `[x]`; the history stays for recall. Only archive deletes, and its delete is soft.
4. Old keys, tools and flags are unchanged: kv_read/kv_write/kv_search work on these keys as on any note; nothing is migrated.
5. Every successful push emits exactly one event `new under <prefix> seq <n>` on one port (Notifier: Real appends a JSON line
   `{project, prefix, seq, key, item, at}` to `<data-dir>/queue-events.jsonl`, Fake records in memory; project is the key the
   socket resolved the name to, item the pushed line). A failed notify does not undo the push; the answer warns. The reader
   that turns it into a session's turn is `chatlog mcp`'s channel (channel.md).

## The ops, in plain English (one request struct, one answer struct; op names the method)
- push(prefix, item[, body]): check the prefix (1..4 segments, so the item key fits the 5-segment limit) and the item (one line,
  1..300 bytes, no " | "). Read every key under the prefix, deleted ones too, of the prefix's own scope (a global list and a project list of one name are two lists); seq = largest last segment of 1..9 digits >= 1, + 1 (1 when none; an old `todo/x/00` head is no item).
  Write `[ ] item` at `<prefix>/<seq>` with if_absent on that key. If the condition fails (another push took it), read again; after 8
  tries refuse. Then notify once. Answer: seq, key.
- claim(prefix, order fifo|lifo, who): read the live items with their bodies; keep those whose head starts with `[ ] `. None: answer
  empty (not an error). fifo takes the smallest seq, lifo the largest. Write the claimed head with if_value = the open head read (and
  the same body). A failed condition: read again, at most 8 times. Answer: the item, its seq, key, body.
- done(prefix, seq[, note, who]): the item must be live and open or claimed; write the done head with if_value = the head read. who
  defaults to the claimer. A done item is refused (done twice is a mistake to see).
- release(prefix, seq): the item must be claimed; write the open head back with if_value.
- ls(prefix): the live items in seq order, with open, claimed, done, other (a head not in these forms, e.g. an old `todo/` note), total
  and progress `done/total`. No live item but deleted ones: archived true, and the deleted items as they last stood.
- read(prefix, cursor, limit): the live items with seq greater than the cursor's seq (0 when the cursor is new), in seq order, any
  state. Reading moves nothing.
- ack(prefix, cursor, seq): move this cursor to seq, if_value on its head (if_absent when new). seq must exist under the prefix and not be
  behind the cursor. Another cursor is never touched.
- archive(prefix[, force]): refused while an item is open or claimed or a cursor has not read the last seq (the refusal names them),
  unless force. Otherwise delete every item and cursor key in one write, each under if_value (soft: kv_read with_deleted 1 reads them).
- List (read-only, for code): one list and one reader's cursor in a single read: the live items in seq order and the seq
  the cursor stands at (0: none acked). It moves nothing; the Stop's pop note reads an agent's plan with it.

## First user
An agent's plan: `task/<agent>` is a fifo list, one item per step, pushed by main or by the agent; `task/<agent>/now` holds
urgent work, read first. The agent's own cursor is its progress: an ack is a step done, k/N is the cursor against the list.
The Stop's pop note reads both lists with the agent's cursor (the agent named by `CHATLOG_AGENT`) and refuses the turn's
end while a step is unacked (docs/hooks.md, "pop PREFIX"). The scripts that start agents are not changed here.

## Surfaces
One MCP tool `kv_queue` with an `op` field (one tool, one description under the 1500-character cap, one argument table, instead of
eight tools that each repeat the prefix/project text); HTTP `POST /kv/queue`; CLI `chatlog q <op>` whose help comes from the same
op table.

## Known limits (code@78f29f2)
- push is not idempotent: a reply lost after the commit and a retry by the caller make two items.
- The event is a hint, the log is the truth: events may land out of seq order across writers, and a crash between commit and notify
  sends none; a subscriber reads from its cursor, never from the events alone. queue-events.jsonl grows without rotation.
- A claim has no lease: a dead claimer's item stays `[~]` until someone runs release.
- Hand-written keys `q/1` and `q/000001` are two keys with one seq; push never writes the short form.
