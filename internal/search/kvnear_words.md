# KVNear in words (near on a store of real size)

Shape. Which notes are kept for a written note (NearCut) and why the meaning search was passed over (Why) are the T in
internal/search/domain. internal/search keeps the two searches, the embed, the store reads and the bound; translate.go
maps the request into the domain's In.

Why. On a store of real size (thousands of kv keys, the server's embedder) every kv_write of a known/ key answered
`near: nearest notes not read: nearest notes by words (embed: context deadline exceeded): context deadline exceeded`.
The word search ran only after the meaning search, with what was left of the one 1 s bound (rel.Budget); the meaning
search took the whole bound, so the words had none.

Measured (a throwaway test, not committed: 5000 notes on 7 shelves, 25 words each, one row per key,
1024-dim unit vectors; warm, two runs each):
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
- The live notes behind the nearest vectors are read once a call, for the union of every written note's ids
  (TestKVNearReadsTheLiveNotesOnceForAllNotes counts the reads): 3 notes cost one ~170 ms read at 5000 notes, not 3.
- The word goroutine recovers a panic into its part's error (it has no request goroutine for net/http to recover);
  a deferred once-only receive stops and waits for it on every way out of KVNear, a meaning-side panic included
  (TestKVNearWordsPanicIsAnError, TestKVNearStopsAndAwaitsTheWordsWhenMeaningAnswersAll).

Trade-off. The word search now starts on every call, also when the meaning search will answer every note: up to
~210 ms of reads at 5000 notes (3 notes x 4 shelves) spent for nothing then, though stopped when meaning answers first.
Taken because a word answer that starts only after the meaning search may get no time at all (the failure above).

Ports (Service fields; nil is the real thing). NearReads: what KVNear reads of the store (KVFind, KVLatestWith);
*store.Store is one; a test counts the reads or sees the 4 shelves searched. NearShare: the meaning search's ctx from
the caller's; nil is meaningCtx (3/4 of what ctx has left, wall clock). The caller's bound is ctx itself (api: 1 s,
rel.Budget); a test passes a bound it ends on demand (fakeBound), so no test waits on a clock. internal/channel's
Clock shape (Now/AfterFunc) is not on this branch; a func field is the smallest port that fits a ctx-shaped bound.

DEFERRED (measured on 5000 notes, see the measure above).
- An index of live ids: the one live read is still KVLatestWith over every vector's id (~170 ms at 5000 notes,
  growing with the store), because the vector query returns every vector (Count) before the shelf and scope filters.
- KVFind's growth: the word search reads each key's last value through latestLive (a GROUP BY over the kv table) per
  KVFind: ~17 ms a shelf at 5000 notes (208-221 ms for 3 notes x 4 shelves); it grows with the table too.

The code, line by line (KVNear).
1. No notes: an empty answer. Resolve the project; Limit 0 is 3.
2. A cancellable ctx for the words from ctx; a channel of size 1; start the word search for every note into it.
3. The meaning search under its share of ctx (NearShare, else meaningCtx), in this goroutine: one embed, each note's
   vector query, then one live read for the union of their ids.
4. Meaning answered every note: stop the words, wait for them, drop their result: By embed.
5. Otherwise wait for the words. Meaning failed: words failed -> error naming both; else By fts, Why from meaningWhy.
6. Meaning answered some: words failed -> error; else the notes without a meaning hit take the words', Why each.
