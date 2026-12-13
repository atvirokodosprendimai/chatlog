# Counters on any kv key, and their sums by prefix

Up: index.md

Why: a counter (inc/dec) on ANY kv key; a read of a path as a tree by prefix sums the counters under
it; a get of a counter (one key, or a prefix as its tree sum) that the hook notes call in their conditions
(docs/hooks.md, "Hook notes"). Written before the code; the tests named in each part check it.

## 1. inc and dec: one write, one transaction

```
kv_write inc: {"a/b/c/00/failers": 1}         # MCP; any key, any shape the kv takes (5 segments, global/ for global)
kv_write dec: {"a/b/c/00/failers": 1}
chatlog kv inc a/b/c/00/failers [N]            # CLI, N defaults to 1; prints the new value alone
chatlog kv dec a/b/c/00/failers [N]
```

- A counter is a note whose value is a base-10 integer (`strconv.ParseInt` of the trimmed value, 64 bits): `"0"`, `"7"`,
  `"-2"`. There is no counter type and no new table: inc writes the new value as a new row of `kv`, so the history keeps
  every step (`kv_read at`) like any write.
- inc adds N, dec subtracts N; N is a whole number from 1 to 1000000000 (MCP: a JSON number or a numeric string). An
  absent key, or one whose last row is a delete, counts from 0. A value may go below 0: the counter is general; a reset is
  `set: {"<key>": "0"}`, which exists already.
- The read of the current value and the insert of the new one run in the write's own transaction (`BEGIN IMMEDIATE`, as
  `if_absent` in docs/kv-cas.md): of N writers adding 1 at once, the key ends exactly N higher, also across processes
  (the hooks write the file themselves).
- The key is read in the scope it is written to (a `global/` key in the global notes, any other in the project's own):
  the same rule as `if_value`. A project's inc of a key that only global holds starts the project's own counter from 0.
- Refused, whole, nothing written: a value that is not an integer, named with the value, its time and its project
  (`refused: inc "k": value "abc" is not a number, written <time> in project [abc1234] shop; nothing written`); a result
  past 64 bits; N out of range or not whole; a key in both inc and dec, or in inc/dec and in set or del; a body or an
  expiry on an inc/dec key (they name set keys).
- inc and dec go with `set`, `del`, `if_absent` and `if_value` in one write: the conditions are checked first, then all of
  it lands or none.
- The answer: `counters: {"<key as written>": <new value>}` beside what a write answered before. A write without inc/dec
  answers byte for byte what it did.
- Store: `KVPlan.Inc` (map key to signed delta; dec is a negative delta) in `KVWritePlan`/`KVWriteOut`, the new values in
  `KVWriteResult.Counters`. The hook notes call the same plan, so one implementation serves MCP, HTTP, CLI and hooks.

## 2. Sums: a key, or a prefix as a tree

```
kv_read prefixes: ["counter/fail/"], sums: 1
-> {"keys": [...the notes, as without sums...],
    "sums": {"counter/fail/": {"total": 9, "counters": 4, "skipped": 0,
                               "levels": {"counter/fail/": 9, "counter/fail/s1/": 5, "counter/fail/s2/": 4}}}}
chatlog kv get counter/fail/ counter/fail/s1/ a/b/c/00/failers    # one line each: PATH<TAB>N; one path: N alone
```

- The field is `sums`, keyed by each prefix asked for. `total` is the sum of the integer values of every live key under
  the prefix, the keys a `kv_read` of that prefix returns (the project's own over global, as always); `counters` is how
  many were summed; `skipped` how many keys under it hold a value that is not an integer (not summed, not an error);
  `levels` maps the prefix and every folder below it that holds a counter (each ending in `/`) to the sum under it:
  `counter/fail/` is every session, `counter/fail/<session>/` one session. At most 500 levels per prefix, the deepest
  cut first, with `levels_cut: <n>` when any were cut.
- A path that does not end in `/` is one key: its value, 0 when absent or deleted; a value that is not an integer is a
  refusal naming it (a get asks for a counter).
- `sums` is opt-in: a `kv_read` without it answers byte for byte what it did. The sums are taken over the `prefixes` of
  the read only (a prefix without a trailing `/` is summed as one key; `kv get` relies on it), at `at`; `stale`,
  `changed_since`, `with_deleted` and `linked_to` do not filter them, and the sums are a second query after the keys (a
  write between the two can make them differ).
- A key that only global holds is summed by a project's read (the project's own over global), but an inc from that
  project starts the project's own counter (part 1): a `kv get` of 5 then an `inc` that prints 1 means exactly that.
- N is plain digits: `+5`, `007`, `1.0`, `1e3` are refused (one check, `api.KVDeltas`, for HTTP, MCP and the CLI).
- A sum is added in key order with a checked add: a sum whose steps pass 64 bits is refused even when the end would fit.
- Store: `KVSum(ctx, KVSumIn{Project, Paths, At}) (KVSumOut, error)`, `KVSumOut.Sums` a map path to
  `KVSumOf{Total, Counters, Skipped, Levels, LevelsCut}`. The hook notes' `count` reads one key through it.

## Not promised (deferred on purpose)

- Counter rows are kept like every write: a counter that moves often grows the history. A compaction of old counter
  rows is later work, measured first.
- No floor or ceiling, no TTL on a counter, no counter type in the schema (no new table or column: a schema change needs the maintainer's decision).
  A count over a time window is a read, not a counter kind: a hook note's `window` counts a key's own rows of the last DUR
  (docs/hooks.md, "window DUR"); the stored value and every sum stay the plain total.
- A sum is read with one query over the prefix's last rows: its cost is that of a `kv_read` of the prefix.
- An older server does not know `inc`, `dec` or `sums`: its `/kv/write` takes an unknown field with a warning that names
  it (docs/kv-cas.md), so it drops inc/dec (a write of only inc/dec is refused there as nothing to write), and it answers
  a `kv_read` with `sums` as without; an older `chatlog mcp` refuses `inc` and `dec` as unknown `kv_write` arguments and
  ignores `sums` (its `kv_read` reads only the arguments it knows). Restart the server with the binary; a caller that sees
  no `counters` (or no `sums`) in the answer talks to an older one.
