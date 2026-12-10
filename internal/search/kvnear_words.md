# KVNear in words (2026-12-10, part I of tunnel: near on a store of live size)

Why. On the live store (thousands of kv keys, the server's embedder) every kv_write of a known/ key answered
`near: nearest notes not read: nearest notes by words (embed: context deadline exceeded): context deadline exceeded`.
The word search ran only after the meaning search, with what was left of the one 1 s bound (rel.Budget); the meaning
search took the whole bound, so the words had none.

Measured (2026-12-10, a throwaway test, not committed: 5000 notes on 7 shelves, 25 words each, one row per key,
1024-dim unit vectors; this host, warm, two runs each):
- (a) the embed call: a fake that answers at once; the live embedder's time is not measured here (no network). Today
  it gets 3/4 of the time left (750 ms of 1 s).
- (b) KVVec.Query over every vector: 11-12 ms. The scan is NOT the cost. What follows it is: KVLatestWith over all
  5000 hit ids, once per written key, 160-183 ms each; the meaning search for 3 notes with a 0 ms embed: 527-540 ms.
  Those reads used the caller's ctx, not the embed's share, so they could run to the end of the bound.
- (c) the word search (store.KVFind per shelf, store.WordShare): 3 notes x 4 shelves: 208-221 ms.
- KVNear today, 1 s bound, 0 ms embed: 544-558 ms, by meaning. A live embed above ~450 ms leaves the words nothing.

Intent. The nearest notes by words answer inside the bound on their own, whatever the meaning search does.

Promise (what a caller of KVNear may believe). ctx bounds the whole call; the word search starts at once beside the
meaning search and has the whole of ctx; the meaning search (embed, vector query, live read) has 3/4 of the time ctx
has left; when the meaning search found notes for every written note they are the answer (By embed) and the word
search is stopped; when it found none for some notes, those notes take the words' (By fts, Why names each); when it
failed, the words are the answer (By fts) and Why says why: "by meaning: no answer within its share of the bound" when
its time ran out (no "deadline exceeded" text), the error's text otherwise; an error only when the words failed and
were needed. No goroutine outlives the call: the word search is always waited for.

Invariants.
- One deadline: ctx's. The meaning part's share is derived from it; nothing waits past it.
- The two searches share nothing mutable: each returns its own map; the words come back over a channel of size 1.
- A words error is dropped only when the words were stopped because the meaning search answered every note.

Deferred.
- The live read after the vector query (KVLatestWith over every vector's id, once per written key: ~170 ms each at
  5000 notes, growing with the store). A cheap cut exists (the ids are the same for every key: read once), not taken
  here; an index of live ids per shelf is the real fix.
- The word search reads each key's last value through latestLive (a GROUP BY over the kv table) per KVFind: ~17 ms
  a shelf at 5000 notes; it grows with the table too.

The code, line by line (KVNear).
1. No notes: an empty answer. Resolve the project; Limit 0 is 3.
2. A cancellable ctx for the words from ctx; a channel of size 1; start the word search for every note into it.
3. The meaning search under its share of ctx (meaningCtx), in this goroutine.
4. Meaning answered every note: stop the words, wait for them, drop their result: By embed.
5. Otherwise wait for the words. Meaning failed: words failed -> error naming both; else By fts, Why from meaningWhy.
6. Meaning answered some: words failed -> error; else the notes without a meaning hit take the words', Why each.
