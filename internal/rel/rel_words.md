# rel in words (written before the code, 2026-12-11; questions as notes after main's measure the same night)

Intent. A note written to rule/, known/, lesson/ or fact/ (global/ too) is told, in the kv_write answer, how it relates
to the 3 notes nearest it, so the writer links the old note in the same turn (global/rule/invalidate-superseded-1931)
and a contradiction reaches the owner. Owner 2026-12-11 00:06 (global/rule/kv-relation-classifier-0006): unreachable or
slower than 1 s -> a default without it.

Measured before the design settled (main, 2026-12-11 00:17, known/qwen3-relation-eval-0017; this agent's own 8 probes):
qwen3-0.6b given ONE prompt with the 7 labels answers one label for every pair (`solves` 123/123 there, `same` 4/4 and
8/8 here, also with the list reversed or as letters); yes/no questions answer differently per pair (one of three asked
here separated an unrelated pair). So the shipped behaviour is the default (`near`, nearest by score); the questions
are notes the owner writes and measures, one per relation, and no line claims a label is reliable.

Promise (what a caller may believe when kv_write returns): the write is committed exactly as before, whatever the
classifier does; when hook/rel is on and a watched key changed, the answer's `relations` names up to 3 nearest notes of
each such key (at most 3 keys per write), each with a label or `near`; the whole step (notes read, nearest, every
question) adds at most 1 s; nothing is linked, nothing is written by it; a failure of any part is a line in
`relations`, never the write's error.

Invariants.
- The classifier is a port (Classifier): HTTP is the Real, Fake for tests; the timer is a port (Timer). No test reaches
  the network or waits on a wall clock.
- An answer is yes or no; a label is one of Labels or Near; nothing else reaches a line.
- Off until a note turns it on (hook/rel = on); the endpoint (hook/classifier/url, hook/classifier/model) and every
  question (hook/rel/ask/<label>) are notes, not code; the code holds only the frame ("compare two notes, answer yes or no").
- Never a link written, never an error from the judgement.

Deferred on purpose.
- The hook/on event: the kv_write result is the PostToolUse text of mcp__chatlog__kv_write, so an existing hook/on note
  (tool = mcp__chatlog__kv_write, out = contradicts, action say ...) can say it; no new event kind.
- Measuring each question (the owner's eval set per label), a cache of answers, a batch call, other uses (open.md).
- Known costs (review 2026-12-11): one judged key asks up to 3 pairs x 6 questions = 18 calls at once, a write of 3
  keys up to 54, all inside the one bound (past it: near); a stray hook/rel/ask/<not a label> note turns the whole
  feature off, said in one line; the ask prefix is read on every watched write, also when hook/rel is off (one read).

Judge, line by line.
1. Budget 0 -> Budget (1 s). Timer nil -> a real time.Timer.
2. Take at most NearMax of Near, in the order given; each starts as Near.
3. Classifier nil -> all Near, Why "no classifier"; no Asks -> all Near, Why names the question notes; no near -> return.
4. Derive a cancellable ctx; start the timer for Budget; one goroutine per (pair, question) calls Classify with that ctx
   and sends (pair, question, word, err) into a channel buffered for every call (a late goroutine never blocks).
5. Loop until every call answered: an answer that comes when the caller's ctx is done ends the loop (Why ctx); an error
   or a word that is not yes/no keeps that slot unknown and the first such reason as Why; yes/no fills the slot; the
   timer firing or ctx done ends the loop with its Why.
6. Each pair: decide(asks, its slots): walk the questions in the order of Asked: yes -> that label; no -> next; unknown
   -> Near (a later yes cannot be read past an unknown earlier one); every no -> Unrelated.
7. By = classifier when any pair got a label (Unrelated counts), else near. Stop the timer, cancel the ctx, return.
