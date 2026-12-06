# chatlog docs

Up: ../README.md

The project's own memory and its design notes: one file a topic, headers here. How an agent organises memory: ../AGENTS.md.

## Index

- open.md | session | 2026-12-06 | ttl=3 | ptr=open.md | where work stopped: open PRs and issues (PR #4 review verdict), local branches not on main (absorb, hermesingest, their join chatjoin, kvfollow, kvsim, linkgen, chatby), what is installed, Next; open first in a new session size=144
- mistakes.md | session | 2026-12-06 | ttl=3 | ptr=mistakes.md | what went wrong, why, the rule and where it lives now; read before a step of the same kind size=254
- playbook.md | code | 2026-12-04 | ttl=3 | ptr=playbook.md | day-to-day use: the rule every session carries, what goes where, how notes are written (recall walks the graph: kv_read follow=5), how a session wakes; docs_test.go checks README and INSTALL point here size=209
- hooks.md | code | 2026-12-03 | ttl=3 | ptr=hooks.md | what `chatlog install` wires into Claude Code settings.json: one command per event and what each prints, the gate piece, karma's linked notes printed whole (KarmaKey, hooks.karma_bytes) size=82
- wake.md | code | 2026-12-06 | ttl=3 | ptr=wake.md | the wake after a compaction or /clear: the whole load is owed until done, the gate and its list, the prefix filter and `heads` (heads without bodies), follow lines (`follow PREFIX DEPTH`, `--follow N`: the kv_link walk around a prefix's keys), the dump's parts (commands, chat, the recent kv keys and recent_minutes) and `chatlog wake done`; wake.json and its unknown keys (a warning) size=178
- wake-list.txt | code | 2026-11-25 | ttl=3 | ptr=wake-list.txt | one machine's wake list (files, kv prefixes, steps), loaded by `chatlog wake load` size=26
- kv-cas.md | code | 2026-12-04 | ttl=3 | ptr=kv-cas.md | design of conditional kv writes (if_absent, if_value), long notes, change feeds, search filters, the 1500-character tool text cap size=61
- kv-walk.md | code | 2026-12-06 | ttl=3 | ptr=kv-walk.md | kv_read follow as a depth 0..10: the walk (shape, cap 500, order), inverse names on in-edges, by on edges and via, rank by a context (embed, fts fallback, rerank, limit, ranked_by), superseded below current, freshness by age, review fixes, the Objects option the wake's follow lines walk with; read before changing kv_read follow, the rank or KVWalk size=70
- kv-queue.md | code | 2026-12-06 | ttl=3 | ptr=kv-queue.md | a kv prefix as a queue / task list (push, claim fifo|lifo atomic, done keeps the key, release, ls k/N, archive soft) and pub/sub (a cursor per reader, ack) on the same log, one event per push (queue-events.jsonl); MCP kv_queue, CLI chatlog q; read before changing a queue op or adding a reader; known limits at the end size=64
- kv-autolink.md | code | 2026-12-06 | ttl=3 | ptr=kv-autolink.md | kv autolink (links from what values name) and --similar (under-linked notes to their nearest by the stored vectors, --dry to pick --min-score), the store calls it may make, measured speed; read before changing autolink or running it on a big store; the plain run's rules are kv-linkgen.md size=42
- kv-linkgen.md | code | 2026-12-06 | ttl=3 | ptr=kv-linkgen.md | kv autolink's rules R1-R8 (named, wording, kartojasi, chat decided_by, commit, families, file lines, URLs), never-list, one transaction, by=src on every edge, undo file written ahead (--undo-file/--undo), --dangling plan + --apply PLAN, --from FILE offline; read before changing the rules or running a write on the live store size=49
- kv-link-by.md | code | 2026-12-06 | ttl=3 | ptr=kv-link-by.md | who stated an edge: kv_link `by` m|me|src (column stated_by, additive), how an add without by keeps the known one, the strongest by under "*", stated in the /kv/link answer for an older server, CLI `chatlog kv link`, the generator's by=src and its file/URL rules, the code in words; read before changing kv_link, by or autolink's writes size=55
- gates.md | code | 2026-11-29 | ttl=3 | ptr=gates.md | the gates (wake, act, look, lookmcp, recall) that refuse a call or block a stop, off until a note turns them on; parameters, defaults, the never-locked-out rule size=69
