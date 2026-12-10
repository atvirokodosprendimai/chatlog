# rel in words (written before the code, 2026-12-11)

Intent. A note written to rule/, known/, lesson/ or fact/ (global/ too) is told, in the kv_write answer, how it relates
to the 3 notes nearest it: same, supersedes, contradicts, solves, problem_of, see_also or unrelated, as a small
classifier answers; so the writer links the old note in the same turn (global/rule/invalidate-superseded-1931) and a
contradiction reaches the owner. Owner 2026-12-11 00:06 (global/rule/kv-relation-classifier-0006): unreachable or
slower than 1 s -> a default without it.

Promise (what a caller may believe when kv_write returns): the write is committed exactly as before, whatever the
classifier does; when hook/rel is on and a watched key changed, the answer's `relations` names up to 3 nearest notes of
each such key (at most 3 keys per write), each with a label or `near`; the whole relation step adds at most 1 s
(embed + classify share one bound); nothing is linked, nothing is written by it; a failure of any part is a line in
`relations` (or `warnings`), never the write's error.

Invariants.
- The classifier is a port (Classifier): HTTP is the Real, Fake for tests; the timer is a port (Timer). No test reaches
  the network or waits on a wall clock.
- A label is one of Labels or Near; nothing else reaches a line.
- Off until a note turns it on (hook/rel = on); the endpoint is notes (hook/classifier/url, hook/classifier/model), not code.
- Never a link written, never an error from the judgement.

Deferred on purpose.
- The hook/on event: the kv_write result is the PostToolUse text of mcp__chatlog__kv_write, so an existing hook/on note
  (tool = mcp__chatlog__kv_write, out = contradicts, action say ...) can say or show it; no new event kind.
- Judging the nearest of a note written through the CLI only answers in its JSON (same endpoint).
- A cache of answers, a batch call of the 3 pairs, a second classifier use (open.md lists them).

Judge, line by line.
1. Budget 0 -> Budget (1 s). Timer nil -> a real time.Timer.
2. Take at most NearMax of Near, in the order given; each starts as Near.
3. Classifier nil -> return all Near, By near, Why "no classifier".
4. Derive a cancellable ctx; start the timer for Budget; one goroutine per pair calls Classify with that ctx and sends
   (index, label, err) into a channel buffered for every pair (so a late goroutine never blocks).
5. Loop until every pair answered: on an answer, a label in Labels sets that pair's label; an error or another word
   keeps Near and keeps the first such reason as Why; on the timer firing or ctx done: stop waiting, Why "no answer in
   <budget>" when no earlier reason, cancel the derived ctx, the rest stay Near.
6. By = classifier when any pair got a label, else near. Stop the timer, cancel the ctx, return.
