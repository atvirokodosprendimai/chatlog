# hookon in words (written before the code)

The contract is docs/hooks.md, "Hook notes: hook/on/<event>/<name>"; this file says each branch of the code in plain words.

## Parse (notes in, notes on and bad keys out)

- Look only at keys that start with `hook/on/` (the read already merged a project's own over `global/`, keys come bare).
- Split the rest on `/`: exactly 2 parts is an on note `<event>/<name>`, exactly 3 is a parameter `<event>/<name>/<param>`;
  any other count is bad.
- `<event>` must be one of prompt, pretool, posttool, stop, substop, else the key is bad.
- `<name>` must match `^[a-z0-9-]{1,32}$`, else bad.
- An on note's value, trimmed and lower-cased: `on` turns the note on, `off` off; anything else is bad and the note is off.
- A parameter name not in {tool, in, out, err, key, counter, count, action} is bad and keeps its note off (whether or not
  the note is on). A parameter the event does not have is the same: `tool` only on pretool/posttool, `out` and `err` only
  on posttool, `key=tool` only on pretool/posttool, `deny` only on pretool.
- Values are checked only for notes that are on (an off note's patterns are not compiled):
  - `tool`: compiled as the gates' tool form (whole name); a compile error is bad.
  - `in`, `out`: the gates' input form (case-insensitive, per line); a compile error is bad.
  - `err`: yes, no or any (any = no condition), else bad.
  - `key`: input (default), tool or none, else bad.
  - `counter`: the name shape `^[a-z0-9-]{1,32}$`, else bad; default the note's own name.
  - `count`: a base-10 integer from 1 to 1000000000, else bad; absent = no threshold (0).
  - `action`: the first word is say, deny, inc, dec or reset. say and deny need a TEXT (the rest, trimmed, not empty).
    inc, dec and reset take at most one more word, a kv KEY. Anything else is bad. A note on with no action is bad
    (the `/action` key is named): it could do nothing.
  - `count` on inc, dec or reset is bad: the count is read after the one write, so a moving note cannot be conditioned
    on it without a second read (the contract's order: moves first, then the counts of say and deny).
- A note with any bad key stays off; the bad keys are returned sorted, each once. The notes on are returned sorted by
  event, then name.

## Match (one event in: which notes hit, the counter keys, the moves)

- A note hits when its event is the event given AND
  - its `tool` is nil or matches the tool name (tool events only),
  - its `in` is nil or matches the text: the tool's text (Bash: the command; else the input JSON compacted) for
    pretool/posttool, the prompt for prompt/stop/substop,
  - posttool only: `err` yes needs Failed true, `err` no needs Failed false; `out` nil or matching the result text.
- A pretool deny note does not hit a call that only turns hook/on notes off or deletes them (gate.Loosens with the
  prefix `hook/on/` and 2 segments): never locked out.
- The key text: `input` the text above with every whitespace run made one space and trimmed; `tool` the tool name;
  `none` the empty text. Its hash: the first 16 hex of sha256 of the key text.
- The counter key: `counter/hook/<counter>/<session>/<hash>`, only when the session matches `^[A-Za-z0-9-]{1,64}$`;
  else there is none. A moving note with an explicit KEY moves that KEY (session or not).
- A hit that needs its own counter (a count threshold, or a move without KEY) and has none is dropped: it passes.
- Moves: inc adds 1, dec subtracts 1 to the key; deltas on one key add up; a key whose deltas sum to 0 is left out.
  Resets: each reset key once. A key both reset and moved: the reset wins, the move is left out (one write cannot
  hold both; a reset means start again).
- Keys: every hit's key (counter or explicit), each once, sorted, to read the counts after the write.
- Hits are returned sorted by name.

## Act (hits and counts after the moves in: context, deny, the rows)

- For each hit in name order: count = Counts[key] (0 when absent).
- A hit with a threshold N acts only when count >= N.
- say: the TEXT with `{count}` and `{key}` (key text cut to 200 bytes) replaced; the texts are joined with a newline.
- deny: only while no deny is chosen yet. It passes (does not act) when the turn was not read (HasTurn false: like the
  gates, no turn no judgement), or when a recall tool (the act gate's default recall pattern) or a scout agent ran in
  the turn after the last same-key call of the turn; with no same-key call in the turn, any recall in the turn passes.
  A same-key call is a call of the turn, not this one (its id is not ToolUseID), that the note's tool and in match and
  whose key text equals the hit's. Else Deny = `chatlog hook/on/<event>/<name>: TEXT` expanded.
- inc, dec, reset: they acted in the write; each is a row with the count read after it.
- Every hit that acts is one Fired: event, name, action word, hash, count.

## rag, similar, minscore, miss (Part A of hookrag_words.md)

Parse:
- `action = rag [PREFIX ...]`: a reading action like say (count allowed, any event). Each PREFIX ends in `/` and, the
  `/` cut, is a key the kv would take (store.CheckKey: no space, no empty segment, at most the kv's depth), and does not
  start with `global/` (the notes are read project over global and a global key counts under its bare prefix already;
  `global/` alone would read as every key); else the `/action` key is bad. No PREFIX: every shelf.
- `minscore`: a number from 0 to 1 (strconv.ParseFloat, NaN refused); else bad. Absent: DefaultMinScore (0.70, measured
  below). On a note whose action is not rag it is bad (it would tune nothing).
- `miss`: a TEXT, not empty; on a note whose action is not rag it is bad (empty is bad too). Absent: an empty pick says
  nothing.
- `key = similar`: any event; the key text is Similar of the query text before its cut (below), its hash as for `input`.

Match:
- The query of a hit: on a failure (posttool, Failed) the error text when it is not blank, else (a blank error, or no
  failure) the text `in` is matched against: a blank error would give every such failure one key and no query; cut to
  MaxQuery (2000) bytes on a rune boundary, then made Similar (below): a mktemp name or a line number is no term a note
  holds, and would lower every note's WordScore. Every hit carries it (Hit.Query); only a rag uses it, for the word
  search, WordScore and the meaning search alike (one query: the meaning search sees the cause, not the run's noise).
- Similar(text), in this order: a mktemp name `tmp.XXXXXX` (6 or more letters and digits) becomes `tmp`; a path keeps
  only its base name: a word (at the start, or after a space, a quote, `(` or `=`) that starts with `/`, `./`, `../` or
  `~/` loses its directories, and a word of directories then a file with an extension (`internal/hook/hookon.go`) loses
  them too; any other word with a `/` stays whole (a subtest `TestA/x`, a package `a/store`: two causes must not merge);
  `:N` and `:N:M` after a word (line, column)
  are cut; a duration (digits, an optional fraction, then ns, us, µs, ms, s, m or h, repeated as Go prints `1m2.5s`) is
  cut; a hex number written with `0x` is cut whole; a bare hex word of 4 or more hex digits is cut when it holds at
  least one digit (`deadbeef` stays: a word, maybe); any other digit run (with
  its `.N` fractions) is cut; whitespace runs become one space, trimmed. Three sampled `go test` failures in three
  TMPDIRs give one key; another cause gives another. By design every number goes, so `exit status 1` and
  `exit status 127` give one key: the words around a number name the cause, the number seldom does alone.
- A `minscore` or `miss` that does not read is not kept on the note (the note is off and the key named anyway).
- A deny's same-key call (passes) computes its key text the same way (Similar of the call's text for key similar).

Act (a rag hit whose count holds):
- Found[name] are the hits the hook found for this note (key, score 0..1). Pick(found, prefixes, minscore): a hit counts
  when its key, `global/` cut, starts with a prefix (none: every key) and its score is minscore or more;
  each key once at its largest score; best score first, ties by key; at most 3 keys.
- One or more keys: the line `memory x{count}: k1 k2 k3` (keys joined by a space; kv_read them). None and a miss: the
  miss text with `{count}` and `{key}` expanded as say's. None and no miss: nothing is said.
- No Found entry under the note's name (no part of the search answered): nothing is said, not the miss (it would say
  "no memory holds this" of a memory never read), and no Fired.
- Else the hit acts (one Fired): action `rag` when keys were said or nothing was, `miss` when the miss was said;
  ActOut.Found[name] is the number of keys said, and the row's input ends with ` found=<k>`.
- WordScore(query, key, head): the share of the query's distinct terms (store.Terms, lower-cased) that the key's and the
  head's terms hold, 0..1; a query with no term scores 0. bm25 is never the score (it is relative to one answer).

The hook (internal/hook/hookon.go), only for rag hits that act:
- Full-text: store.KVFind with the query, once per PREFIX (once with no prefix when none), 30 each; each found note
  scored by WordScore. A failure is logged; that part is empty.
- Meaning: Deps.Recall (nil: skipped) with the query, 30, inside recallBudget; each hit's cosine is its score. A failure
  or a timeout is logged; that part is empty. The call passes either way.
- Both lists go to Act as Found[name]; Pick keeps each key once at its larger score. When every part failed (each word
  search and the meaning search, or the words failed and Recall is nil) the name is left out of Found: Act says nothing.
  One part that answered is judged on.

DefaultMinScore = 0.70, measured 2026-12-10 on the live chatlog kv (kv_search, cosine, limit 3 to 5):

| query (real error words) | best true hit | best false hit |
|---|---|---|
| `scripts/fleet-agent.sh: line 179: d: unbound variable` | known/fleet-agent-stop-d 0.874 | sit/使/sig/2 0.626 |
| `go: flag must be first: go test -C` | known/go-test-C-goq 0.763 | sit/試/sig/1 0.670 (a pattern, not the cause) |
| `kernel unix socket bind invalid argument long TMPDIR` | lesson/memq58-tmpdir-long-0553 0.730 | none in top 3 |
| `bash: rv: unbound variable` | lesson/human-sync-rv-unbound-1111 0.685 (missed) | known/fleet-agent-stop-d 0.662 (another script) |
| `listen unix /tmp/x/chatlog.sock: bind: invalid argument` | lesson/memq58-tmpdir-long-0553 0.611 (missed) | sit/記/sig/1 0.575 |
| `Exit code 1 --- FAIL: TestBind listen unix: bind: invalid argument FAIL` | not in top 5 | known/adr-done-needs-locked-red 0.594 |
| `fatal: not a git repository ...` (no note) | none | known/go-test-C-goq 0.591 |
| `npm ERR! code ERESOLVE ...` (no note) | none | audit/tools/0034/... 0.565 |
| `ModuleNotFoundError: No module named 'pandas'` (no note) | none | audit/tools/0012/... 0.550 |
| `panic: runtime error: invalid memory address ...` (no note) | none | now/island_aqw 0.563 |
| `pthread_create SIGABRT` (no note) | none | map/tools/web/flare 0.538 |

The largest false score seen is 0.670; 0.70 is above it, so no false hit above passes; two true hits (0.685, 0.611)
are lost: a miss costs a recall the agent can still make, a false key costs trust in every later line.
