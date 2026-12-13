# kvjoin.go in words

Up: candidates_words.md (how one kv search pages the ranking). The design, its promise and what waits: docs/kv-cas.md section 6.

Shape. The phrasings' cleaning and the join are the T in internal/search/domain (Queries, Join: one In, one Out each,
table tests). internal/search keeps the embed, the paged searches and the side by side run; translate.go maps the hits
into the domain by place and back, and kvjoin.go gives the domain's too-many error the store.ErrRefused prefix.

## Intent

A kv search may carry several phrasings of one question. Each phrasing is searched as one search is; the answers are joined
by note at the best score and cut to the limit. One phrasing gives exactly the answer of the search before this change.

## Invariants

- One phrasing: the list its search answered is returned as it is (same notes, order, scores, used tail).
- Several: each (project, key) once, at the highest score any phrasing gave it; the limit is cut after the join.
- The order of a joined answer is the order one search gives: the project's own and global notes first, by score
  (larger first, ties by key, then project), then the used projects' notes in what is left of the limit.
- Blank phrasings are dropped and an exact repeat is searched once; more than 8 phrasings is a refusal (store.ErrRefused).
- By meaning, the embedder is asked once for every phrasing; the searches run side by side, each writing only its own slot.

## The code, line by line

kvQueries(qs):
1. Walk qs in order; skip a string whose trimmed form is empty, and a string seen before (exact bytes).
2. Keep the rest in order. More than maxKVQueries (8) kept: return an error wrapping store.ErrRefused that names the count.

joinKVHits(lists, limit):
1. Exactly one list: return it unchanged.
2. Walk every list, every hit, in order. The first hit of a (project, key) is appended to `all` and its index noted; a
   later hit of the same note replaces it only when its score is strictly greater (equal keeps the first).
3. Split `all` into own (Used false) and used (Used true).
4. Sort each: score descending; equal score by key ascending; equal key by project ascending.
5. Answer = a new slice (never nil) with the first min(len(own), limit) own hits (none when limit <= 0), then the first
   limit - len(answer) used hits (none when that is <= 0).

KVSearchMany(in):
1. Clean in.Queries by kvQueries; a refusal is returned.
2. Limit <= 0 becomes 10.
3. FTS: kvFindMany. Otherwise no phrasing left: the error "empty query" (as KVSearch); else kvSearchMany.

kvSearchMany(in, qs):
1. Resolve the project first; an unknown one is an error before the embedder is asked.
2. One TEI.Embed call with every phrasing, bounded by queryEmbedWait.
3. The source (chunks or the chromem index) decided once by kvChunks for the vectors' length: every phrasing reads it.
4. One vector: its paged search (kvSearchFrom) in this goroutine. More: one goroutine per vector (sync.WaitGroup.Go),
   each writing only lists[i] and errs[i], under a context the first failing search cancels; wait for all.
5. Any error: the errors joined, no hits. Else joinKVHits(lists, limit).

kvFindMany(in, qs):
1. No phrasing: one search of the empty query (the store answers it with no hits, as before).
2. One store.KVFind per phrasing, one after another (milliseconds each); an error stops and is returned.
3. Each answer turned into hits by KVFoundHits (the bm25 score as the score); joinKVHits(lists, limit).

KVSearch(q) is the one-phrasing case: blank q is "empty query", limit <= 0 is 10, then kvSearchMany with [q].

## Deferred

A context sentence through the reranker; chat_search phrasings; a weight per phrasing (docs/kv-cas.md section 6).
