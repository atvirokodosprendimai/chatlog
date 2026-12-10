# hook notes: rag, similar, miss, window, in words (written before the code, 2026-12-10)

The owner, 2026-12-10 (kv global/rule/flaky-node-and-fail-rag-2227, global/rule/hook-rag-top3-keys-2230,
global/rule/hook-fail-no-memory-tmp-2231): when a failure repeats N times, show what memory already holds about it, only
the top 3 KEYS by a very high score (a key names itself); when memory holds nothing, a counter of the SIMILAR error over a
time window says "you keep failing here" after more than 3. The contract grows docs/hooks.md, "Hook notes".

## The example these words serve

```
hook/on/posttool/failsim = on    /tool = Bash  /err = yes  /key = similar  /action = inc
hook/on/posttool/failrag = on    /tool = Bash  /err = yes  /key = similar  /counter = failsim
                                 /window = 1h  /count = 4  /minscore = <default>
                                 /action = rag known/ lesson/ rule/ tool/
                                 /miss = you keep failing here ({count} times): no memory holds this error yet: stop, recall/scout, then write the problem (known/ + problem_of) before the next try
```

## Part A: action rag, key similar, param minscore, param miss

- `action = rag [PREFIX ...]`: a reading action, like `say`: it acts only when the note's count holds (count N: the
  counter for this key is N or more). PREFIX: zero or more kv prefixes, each ending in `/`; none = every shelf. Any
  event (the query below needs a text).
- The query: on a failure (`posttool`, the call failed) the error text; else the matched text (`in`'s text: the Bash
  command, another tool's input, the prompt). Cut to a bound before the search.
- The search (impure, in internal/hook, behind a port the test fakes): full-text always (store.KVFind, no server);
  by meaning (Deps.Recall, the server's embedder) only when it answers inside a budget; a search that fails or runs out
  is logged and that part is empty; the call passes.
- The score a hit is judged by is ONE scale 0..1, so one minscore means one thing: a meaning hit's cosine; a word hit's
  bm25 is not absolute (store/kvfind.go:59, "comparable within one answer only"), so a word hit is scored by what is
  absolute in it (the share of the query's terms the hit's key and head hold), never by bm25. A key found both ways
  takes the larger.
- The pick (pure, hookon): hits under the PREFIXes (a `global/` key counts under its bare prefix), at or above
  minscore, best score first, ties by key, each key once, at most 3: only the keys, no values, no bodies.
- `minscore` = a number from 0 to 1, default DEFAULT_MINSCORE: very high, chosen on real notes and real errors (the
  number and the measure go in docs/hooks.md).
- `miss = TEXT`: said (as `say`, `{count}` and `{key}` expanded) when the rag acts and the pick is empty. No miss: an
  empty pick says nothing.
- What is added to the context: one line, `memory x{count}: <key> <key> <key>` (kv_read them before the next try), or
  the miss text, or nothing.
- `key = similar`: the counter is kept by the SIMILAR text, not the exact one: the error text on a failure (else the
  matched text) with what changes between runs of one cause taken out: temp dirs, paths to their base name, hex ids,
  line and column numbers, other digit runs, durations; whitespace made one. Three real error variants of one cause
  give one key (a test says so on sampled texts).
- The row of a rag that acted: `HookOn`, input `rag key=<hash> count=<n> found=<k>` or `miss ...`.

## Part B: param window DUR

- `window = DUR` (Go duration, 1s .. 720h) on a reading note (say, deny, rag, with or without count): its count is the
  number of events of the counter's key in the last DUR, not the whole total. Bad on a moving note (inc, dec, reset)
  as `count` is: the moves stay plain incs, the window is how the count is READ.
- An event is an inc of the key; a reset (a `0` row) starts again; a dec takes one back. The count is read from the
  kv's own rows of the key (every inc is a row with its time already): no new table, no new column (a schema change is
  the owner's). The time is the hook's clock (Deps.Now): tests give a fake.
- The stored counter keeps its plain total: `kv_read sums` and `chatlog kv get` answer what they did (the sums stay
  right); only a note with a window reads the windowed count.

## Promise (what a caller may believe when it returns)

- A note without rag, similar, miss or window: Parse, Match, Act and the hook answer byte for byte what they did.
- A rag prints at most 3 keys, each at or above minscore and under its prefixes, never a value or a body.
- A windowed count never counts an event older than DUR by the hook's clock.

## Deferred on purpose

- Old counter rows are not removed (the history keeps them; compaction is docs/kv-counter.md's later work): "temp" is
  the window of the read, not a delete.
- No rerank, no fusion of the two lists beyond the larger score per key.
- The rag search's cost on a large kv is measured once in the real-binary run, not budgeted per shelf.
