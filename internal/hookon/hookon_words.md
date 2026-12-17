# hookon in words (written before the code)

The contract is docs/hooks.md, "Hook notes: hook/on/<event>/<name>"; this file says each branch of the code in plain words.

## Parse (notes in, notes on and bad keys out)

- Look only at keys that start with `hook/on/` (the read already merged a project's own over `global/`, keys come bare).
- Split the rest on `/`: exactly 2 parts is an on note `<event>/<name>`, exactly 3 is a parameter `<event>/<name>/<param>`;
  any other count is bad.
- `<event>` must be one of prompt, pretool, posttool, denied, stop, substop, else the key is bad.
- `<name>` must match `^[a-z0-9-]{1,32}$`, else bad.
- An on note's value, trimmed and lower-cased: `on` turns the note on, `off` off; anything else is bad and the note is off.
- A parameter name not in {tool, in, notin, out, err, key, counter, count, window, action, minscore, miss, before, when,
  intent, deny, match, lift, actor, entry, max} is bad and keeps its note off (whether or not the note is on). A parameter the event does
  not have is the same: `tool` and `match` only on pretool/posttool/denied, `out` only on posttool/denied, `err` only
  on posttool, `key=tool` only on a tool event, `intent`, `deny` and `lift` only on pretool; `minscore` and `miss`
  only on a rag note, `deny` only on a rag note, `lift` only on a deny note.
- Values are checked only for notes that are on (an off note's patterns are not compiled):
  - `tool`: compiled as the gates' tool form (whole name); a compile error is bad.
  - `in`, `out`: the gates' input form (case-insensitive, per line); a compile error is bad.
  - `err`: yes, no or any (any = no condition), else bad.
  - `key`: input (default), tool, none or similar, else bad.
  - `counter`: the name shape `^[a-z0-9-]{1,32}$`, else bad; default the note's own name.
  - `count`: a base-10 integer from 1 to 1000000000, else bad; absent = no threshold (0).
  - `max`: a base-10 integer from 1 to 1000000000, else bad; absent = no upper bound; below `count` is bad; bad on inc, dec, reset and pop (key `/max`) and on attention and kind (key `/action`).
  - `action`: the first word is say, deny, inc, dec, reset or rag. say and deny need a TEXT (the rest, trimmed, not
    empty); rag takes prefixes (below, "rag, similar, minscore, miss").
    inc, dec and reset take at most one more word, a kv KEY. Anything else is bad. A note on with no action is bad
    (the `/action` key is named): it could do nothing.
  - `count` or `max` on inc, dec or reset is bad: the count is read after the one write, so a moving note cannot be conditioned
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
- A hit that needs its own counter (a count threshold, a max, or a move without KEY) and has none is dropped: it passes.
- Moves: inc adds 1, dec subtracts 1 to the key; deltas on one key add up; a key whose deltas sum to 0 is left out.
  Resets: each reset key once. A key both reset and moved: the reset wins, the move is left out (one write cannot
  hold both; a reset means start again).
- Keys: every hit's key (counter or explicit), each once, sorted, to read the counts after the write.
- Hits are returned sorted by name.

## Act (hits and counts after the moves in: context, deny, the rows)

- For each hit in name order: count = Counts[key] (0 when absent).
- A hit with a threshold N acts only when count >= N, and a hit with a max M only when count <= M.
- say: the TEXT with `{count}` and `{key}` (key text cut to 200 bytes) replaced; the texts are joined with a newline.
- deny: only while no deny is chosen yet. It passes (does not act) when the turn was not read (HasTurn false: no
  transcript turn and no hook rows of the session, know.TurnFrom's Source none; like the
  gates, no turn no judgement), or when a recall tool (the act gate's default recall pattern) or a scout agent ran in
  the turn after the last same-key call of the turn; with no same-key call in the turn, any recall in the turn passes.
  A same-key call is a call of the turn, not this one (its id is not ToolUseID), that the note's tool and in match and
  whose key text equals the hit's. Else Deny = `chatlog hook/on/<event>/<name>: TEXT` expanded.
- inc, dec, reset: they acted in the write; each is a row with the count read after it.
- Every hit that acts is one Fired: event, name, action word, hash, count.

## PermissionDenied (event word `denied`, written before the code)

What the installed binary says (Claude Code 2.1.309, `strings` on its binary, searched in a file):
- The input, built in one function: `hook_event_name:"PermissionDenied",tool_name:e,tool_input:r,tool_use_id:n,reason:s,...lne(e,h)`,
  where `lne` adds `{mcp_server:...}` only for an MCP tool. The help text: `PermissionDenied:{summary:"After auto mode
  classifier denies a tool call",description:"Input to command is JSON with tool_name, tool_input, tool_use_id, and reason.`
  The classifier's prompt: `The reason MUST begin with the exact name of the matching BLOCK rule in square brackets (e.g.
  [Irreversible Local Destruction])`.
- The output schema: `u({hookEventName:A("PermissionDenied"),retry:O().optional()})`, and the reader keeps only
  `case"PermissionDenied":K.retry=e.hookSpecificOutput.retry`; every neighbour (PostToolUseFailure, Stop, ...) has
  `additionalContext:o().optional()`, this one has not. So additionalContext: NO. Nothing a hook prints at this event
  reaches the model, except `retry:true` (`Return {"hookSpecificOutput":{"hookEventName":"PermissionDenied","retry":true}}
  to tell the model it may retry.`).
- The matcher is the tool name (`case"PermissionDenied":return e.tool_name`), as PreToolUse's: install it with `*`.

The hook (internal/hook):
- `chatlog hook PermissionDenied` closes the call's tools row (by `tool_use_id`, the one PreToolUse opened) with
  `[denied: <reason>]` (redacted and cut as any field; a call that touches a dotenv file keeps `[denied: ` + the dotenv
  marker + `]`, never the reason's text); with no open row it writes the call's own row with that output, as
  PostToolUseFailure does. Pieces off `tools`: no row. It pushes no transcript (a tool event).
- A shape it does not know (no `tool_use_id`, or no `reason`): the row is still closed or written with what is there
  (`[denied]` without a reason), the missing field is logged, and the call passes.
- It prints nothing, ever: no retry (the classifier's refusal stands), no context (the event takes none).

The notes (internal/hookon), event word `denied`:
- Parameters: `tool` (a tool event), `in` (over the tool text, as pretool's), `out` (over the reason), `key` (input, tool
  or none), `counter`, `count`, `action`; and what any event takes from the other parts (`window`, a reading action such
  as `rag`). `err` is posttool's only: bad here.
- Actions: say, inc, dec, reset. deny is pretool's only (the call is already denied): bad here.
- A `say` (and any reading action's text) cannot be injected at this event (no additionalContext, above). It is kept as
  an owed text: a `HookOnSay` row of the session holding the text (a second owed text before it is printed is joined
  under the first, newline between). The session's next UserPromptSubmit, PreToolUse, PostToolUse or PostToolUseFailure
  that reads the hook notes and finds a `denied` note on prints it once, before that event's own note texts, and clears
  it with an empty `HookOnSay` row (the Check row's way). Stop and SubagentStop do not print it (a Stop's context makes
  the turn go on). A session id that is empty keeps no owed text.
- Two hooks of one session at once (parallel tool calls; found in review): the append (read the owed text, write it
  with the new one under it) and the take (read it, write the empty row) are each ONE write transaction of the store
  (store.AppendInput, store.TakeInput), so two denials at once lose neither text and of two hooks at once only one
  prints it.
- The cap: each text is redacted and cut to `hooks.max_field_bytes` alone; when the joined text passes the cap the
  OLDEST texts go, whole lines first, so the newest denial's text is the one kept.
- With no `denied` note on, no event reads the owed row: no extra read, every answer byte for byte as before.

Known limits (decided here): an owed text waits while no `denied` note is on and is printed when one is turned on again;
a subagent's denial shares the session's owed row, so the next hook of the session (the subagent's or the main
thread's) prints it; a PreToolUse a gate refused does not print it (it waits for the next).

## window DUR (a count over the last DUR; hookrag_words.md, Part B)

- Parse: `window` is a Go duration (time.ParseDuration) from 1s to 720h, any event. A value that does not parse, or is
  outside that range, is bad (the `/window` key is named). On a moving note (inc, dec, reset) it is bad as `count` is:
  the moves stay plain incs, the window is how a reading note reads the count. Any other action takes it (say, deny,
  and what is added later). Absent: 0, no window.
- Match: a hit with a key and a window asks for that key's count over that window: the pair (key, window) is in
  `Windows`, each pair once, sorted by key then window. A hit with a window is not in `Keys` for that read (a key read
  both ways, by two notes, is in both). A hit with no key (no session) asks for nothing and counts 0, as without window.
- The read (impure, internal/hook, after the one write, beside the plain sums): for each pair, since = the hook's clock
  (Deps.Now) minus the window; store.KVRowsSince(project, key, since, WindowRows) gives the key's rows in the scope a write of it
  lands in (a `global/` key the global notes, any other the project's own), in write order (rid): from the row just
  before the first row stamped at or after since (by rid) to the last; no row stamped at or after since: none (the count
  is 0). A row written later with an older stamp (a clock that stepped back) stays in and only sets the value the next
  rises from. At most WindowRows+1 (10001) rows, the latest: past that the read is cut, its first row only the value
  the rest rise from, and only the latest 10000 rows of the window are counted (an undercount, said; a hot key with a
  720h window costs a bounded read on every event). The query:
  `WITH f AS (SELECT min(rid) AS r FROM kv WHERE key = ? AND project = ? AND time >= ?) SELECT value, time, deleted FROM
  (SELECT rid, value, time, deleted FROM kv, f WHERE key = ? AND project = ? AND rid >= COALESCE((SELECT max(rid) FROM kv
  WHERE key = ? AND project = ? AND rid < f.r), f.r) ORDER BY rid DESC LIMIT 10001) ORDER BY rid`. A row stamped after
  the hook's now is counted (the store's clock and the hook's may differ by the write's time).
- The count (pure, hookon.Windowed, rows in, since in): walk the rows in order with the value before them (0 at first)
  and a count (0 at first). A row's value is its integer; a delete, a value 0 or a value that is not an integer is 0 and
  starts again: the count is 0 (whatever its time). Any other row stamped at or after since adds its value minus the
  value before it (an inc of N adds N, a dec takes back), the count never below 0. A row stamped before since only
  sets the value before the next. The answer is the count. So events at t0, t0+40m, t0+70m, t0+80m read at t0+90m with
  window 1h count 3; with a reset at t0+75m, 1.
- Act: a hit with a window takes its count from `Windowed[(key, window)]`, one without from `Counts[key]`, both 0 when
  absent; the threshold, the texts, the deny and the Fired row are as above with that count.
- The plain total is never touched: no write, no new table or column; `kv_read sums` and `chatlog kv get` answer as
  before. Old rows stay (the window is how they are read, not a delete).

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
- The query of a hit: on a failure (posttool, Failed) the error text when its Similar text is not empty, else (a blank
  error, an error of only numbers or ids such as `12345`, or no failure) the text `in` is matched against: such an error
  would give every such failure one key (the hash of "") and no query; the similar key falls back the same way; cut to
  MaxQuery (2000) bytes on a rune boundary, then made Similar (below): a mktemp name or a line number is no term a note
  holds, and would lower every note's WordScore. Every hit carries it (Hit.Query); only a rag uses it, for the word
  search, WordScore and the meaning search alike (one query: the meaning search sees the cause, not the run's noise).
- The text Similar reads, for the key and for the query, is cut first to MaxSimilar (64 KB) on a rune boundary: a huge
  error costs the regexes no more than that, and two errors alike in their first 64 KB are one key.
- Similar(text), in this order: a mktemp name `tmp.XXXXXX` (6 or more letters and digits) becomes `tmp`; a path keeps
  only its base name: a word (at the start, or after a space, a quote, `(` or `=`) that starts with `/`, `./`, `../` or
  `~/` loses its directories, and a word of directories then a file with an extension (`internal/hook/hookon.go`) loses
  them too; any other word with a `/` stays whole (a subtest `TestA/x`, a package `a/store`: two causes must not merge);
  `:N` and `:N:M` after a word (line, column)
  are cut; a duration (digits, an optional fraction, then ns, us, µs, ms, s, m or h, repeated as Go prints `1m2.5s`) is
  cut; a hex number written with `0x` is cut whole; a bare hex word is cut when it is 4 or more hex digits holding at
  least one digit, or 8 or more of the letters a-f alone (`deadbeefcafe`: an id of letters only; a word of 8 such letters
  is rare); any other digit run (with
  its `.N` fractions) is cut; whitespace runs become one space, trimmed. Three sampled `go test` failures in three
  TMPDIRs give one key; another cause gives another. By design every number goes, so `exit status 1` and
  `exit status 127` give one key: the words around a number name the cause, the number seldom does alone.
- A `minscore` or `miss` that does not read is not kept on the note (the note is off and the key named anyway).
- A deny's same-key call (passes) computes its key text the same way (Similar of the call's text for key similar).

Act (a rag hit whose count holds):
- Found[name] are the hits the hook found for this note (key, score 0..1). Pick(found, prefixes, minscore): a hit counts
  when its key, `global/` cut, starts with a prefix (none: every key, except `hook/` and `counter/` ones: a note's own
  miss text or a counter is no memory) and its score is minscore or more;
  each key once at its largest score; best score first, ties by key; at most 3 keys.
- One or more keys: the line `memory x{count}: k1 k2 k3` (keys joined by a space; kv_read them); with a count of 0 (a
  rag with no counter) `memory: k1 k2 k3`. None and a miss: the
  miss text with `{count}` and `{key}` expanded as say's. None and no miss: nothing is said.
- No Found entry under the note's name (no part of the search answered): nothing is said, not the miss (it would say
  "no memory holds this" of a memory never read), and no Fired.
- Else the hit acts (one Fired): action `rag` when keys were said or nothing was, `miss` when the miss was said;
  ActOut.Found[name] is the number of keys said, and the row's input ends with ` found=<k>`.
- WordScore(query, key, head): the terms of the query (store.Terms, lower-cased, distinct) that the key's and the head's
  terms hold, over the number of query terms but at least MinTerms (4): `Killed` or `permission denied` alone is no
  cause, and a note that holds those words would else score 1.0 (0.25 and 0.5 now, under 0.70); 0..1; a query with no
  term scores 0. bm25 is never the score (it is relative to one answer).

The hook (internal/hook/hookon.go), only for rag hits that act:
- Full-text: store.KVFind with the query, once per PREFIX (once with no prefix when none), 30 each; each found note
  scored by WordScore. A failure is logged; that part is empty. A query with no term (store.Terms empty) is not
  searched by words: KVFind would answer [] without a search, and that part does not count as answered.
- Meaning: Deps.Recall (nil: skipped) with the query, inside recallBudget, asked for 30 notes when the rag names no
  prefix and 100 when it does (the meaning search knows no prefix: thirty keys of other shelves with a higher cosine
  would else hide every hit under the prefixes); each hit's cosine is its score, read as
  the float32 it is (Score32: its shortest decimal, so a cosine 0.7 is 0.7, not 0.69999998, and passes a minscore of
  0.70). A failure or a timeout is logged; that part is empty. The call passes either way.
- Both lists go to Act as Found[name]; Pick keeps each key once at its larger score. When every part failed (each word
  search and the meaning search, or the words failed and Recall is nil) the name is left out of Found: Act says nothing.
  One part that answered is judged on.

DefaultMinScore = 0.70, measured on a sample of notes (kv_search, cosine, limit 3 to 5):

| query (error words; the keys renamed here) | best true hit | best false hit |
|---|---|---|
| `scripts/run.sh: line 179: d: unbound variable` | known/run-script-unbound 0.874 | situation/a/sig/2 0.626 |
| `go: flag must be first: go test -C` | known/go-test-flag-order 0.763 | situation/b/sig/1 0.670 (a pattern, not the cause) |
| `kernel unix socket bind invalid argument long TMPDIR` | known/socket-path-too-long 0.730 | none in top 3 |
| `bash: rv: unbound variable` | known/sync-script-unbound 0.685 (missed) | known/run-script-unbound 0.662 (another script) |
| `listen unix /tmp/x/chatlog.sock: bind: invalid argument` | known/socket-path-too-long 0.611 (missed) | situation/c/sig/1 0.575 |
| `Exit code 1 --- FAIL: TestBind listen unix: bind: invalid argument FAIL` | not in top 5 | known/red-test-first 0.594 |
| `fatal: not a git repository ...` (no note) | none | known/go-test-flag-order 0.591 |
| `npm ERR! code ERESOLVE ...` (no note) | none | audit/a/... 0.565 |
| `ModuleNotFoundError: No module named 'pandas'` (no note) | none | audit/b/... 0.550 |
| `panic: runtime error: invalid memory address ...` (no note) | none | state/x 0.563 |
| `pthread_create SIGABRT` (no note) | none | code/web/y 0.538 |

The largest false score seen is 0.670; 0.70 is above it, so no false hit above passes; two true hits (0.685, 0.611)
are lost: a miss costs a recall the agent can still make, a false key costs trust in every later line.

## before, when: the solution reminder (the reminder design, written before the code)

The want: when a Bash call SUCCEEDS while the session has pending > 0 and the same command FAILED before in that
session, say ONCE a reminder (an example note: `fixed? note the fix`). A note is preferred to code; the code below is only
what a note could not say.

What the notes already say, and what they cannot (checked against Match and the hook, d451193):
- "the same command": `key input` (the default) is shared by a failure and a success of one command (the command text,
  whitespace made one). `key similar` is not: on a failure it keys the ERROR text, on a success the command. So the
  per-command counter is `key input`: a failure note `inc`s it, a success note reads it.
- "once": the success must zero it, or every later success of the command says it again. A `reset` of that counter on
  the success is written in the event's one write BEFORE the counts are read (internal/hook hookOn), so a say note of the
  same counter reads 0 and never fires. A `dec` does not help: after any number of failures it either says on every
  later success or never. Hookon cannot say "say, then reset" in one event: CODE PIECE 1.
- "while pending > 0": a note reads one counter; this one must read two (its command's counter and the session's
  `pending`, key none). CODE PIECE 2.

Options weighed:
- Note only: not possible (above).
- Piece 1 alone, `before = yes`: a reading note's count is read BEFORE the event's write. The hook already reads the
  reset keys before the write (the idle check, one KVSum); the before keys join that one read. Cost: one parameter,
  one Hit field, one MatchOut list, one ActIn map, a third map argument to CountIn/Acts. With it the reminder is three
  notes: an inc on failure, a say with `before yes` on success, a reset on success.
- Piece 2, `when = COUNTER`: the note acts only while that counter's session key (key none: one per session) is 1 or
  more, read after the write with the other counts. Cost: one parameter, one Hit field, its key in `Keys`, one check in
  Act. Needed only for the "pending > 0" half; drop the `/when` note to drop that gate.
- Rejected: a "reset after the says" action order (changes what every live reset note does), a second read after the
  says (a second write), reusing the `fail` counter (posttool/fail may be off; the reminder must not
  depend on it, and must not change failsay/failok).

The PROMISE: a note with `before yes` acts on, says and records the count its key held when the event began (before any
inc, dec or reset of this event); a note with `when C` acts only when `counter/hook/C/<session>/<sha16("")>` is 1 or
more after the event's write. A note with neither answers byte for byte as before; no live note changes.

DEFERRED on purpose: `before` with a `window` (bad: the window reads rows, not the sum); `when` with a key other than
none, or a threshold other than 1; `when` on a moving note (bad, as `count` is: a move cannot wait on a read).

Parse:
- `before`: `yes` or `no` (default no), any event; another value is bad. `yes` on a moving note (inc, dec, reset) is
  bad; `yes` with a `window` is bad.
- `when`: a counter name (`^[a-z0-9-]{1,32}$`), any event; another value is bad; on a moving note it is bad.
Match:
- A hit with `when C` needs a session (the counter key is the session's): with no session it is dropped, it passes.
  Its key `counter/hook/C/<session>/<sha16("")>` is Hit.When and goes into Keys (read after the write).
- A hit with `before yes` and a key puts its key into `Before` (each once, sorted) instead of `Keys`.
The hook:
- The pre-write read reads Resets and Before in one KVSum (when either is not empty); the idle check reads its sums for
  the resets as before; the sums of the Before keys are ActIn.Before (absent: 0).
Act and CountIn:
- CountIn: a window: Windowed; else `before yes`: Before[key]; else Counts[key].
- A hit with a When key acts only when Counts[When] >= 1 (checked before its threshold; a rag's search is skipped too,
  through Acts).

The reminder as notes (key input default, counter `fixed`, which no other note uses):
```
hook/on/posttool/solvedinc = on   /tool = Bash  /err = yes  /counter = fixed  /action = inc
hook/on/posttool/solvedsay = on   /tool = Bash  /err = no   /counter = fixed  /count = 1  /before = yes  /when = pending
                               /action = say fixed? write the solution + solved_by (the problem's known/ key)
hook/on/posttool/solvedok = on    /tool = Bash  /err = no   /counter = fixed  /action = reset
```

Known limits (found in review, accepted):
- The race: the before read and the reset write are two transactions, not one. Two successes of one command at once
  (parallel calls) can both read the count before either resets it, and both say. A failure's inc that lands between
  the read and the reset to 0 is lost. The real fix is a compare-and-reset in the store: DEFERRED.
- A failing pre-write read (KVSum) skips the whole event's moves, logged, and the call passes. Before, only an event
  with a reset read before the write; now an event with a before note on does too.
- No session id: a when note passes (it hits nothing). A before note with no count stays a hit with an empty key: its
  count and `{count}` are 0.
- An older binary marks solvedsay bad (`/before` and `/when` are parameters it does not know; named at the prompt) and
  keeps solvedinc and solvedok running: nothing is said, the counters still move.

## push PREFIX (docs/hooks.md, "push PREFIX")

- Parse: `action = push PREFIX` reads only on posttool and denied, with exactly one word after push: one trailing `/`
  is dropped, the kv must take it as a key, and with `global/` cut it has 1 to 3 segments, none empty (`global` alone
  is no prefix). The note's Text is the prefix. Anything else, or any other event, names `/action` bad. `minscore` and
  `miss` stay a rag's only.
- Match: a push note hits as a say does, but its list is named by the session: with no valid session id it passes, as
  a move without KEY does.
- Act: a push hit that acts says nothing; it goes into Pushes and is one Fired row with the action `push`.
- The hook: for each of Pushes it builds the item (pushItem, internal/hook/hookpush.go) and pushes it through kvq's push
  to `PREFIX/<session8>` in the hook's project; a push that fails is logged and the call passes.
- The item of a denial (PermissionDenied) keeps the classifier's rule, the text of the reason's leading `[...]`, apart
  from the rest of the reason; a reason that does not open with `[` or never closes it has no rule and is all reason.

## pop PREFIX (docs/hooks.md, "pop PREFIX")

- Parse: `action = pop PREFIX` reads only at stop, with exactly one word after pop that is a push's prefix once `{agent}`
  in it is read as one segment (so the urgent list `PREFIX/now` fits the store's depth too): one trailing `/` is dropped,
  and the note's Text is the prefix with `{agent}` kept for the hook to fill. Anything else, or any other event (substop
  included), names `/action` bad.
- Match: a pop note hits with no counter and no session needed: what it reads is the agent's queue, after the hook's own
  match.
- Act: a pop hit that matches says nothing, blocks nothing and is no Fired row; it goes into Pops, in name order. The
  hook reads the queue of the first and may block with its next item, and writes the row itself when it does.

## rag at pretool, deny, intent (docs/hooks.md, "rag at pretool, deny, intent")

- Parse: `intent` is a pattern in the gates' input form, on pretool only (elsewhere bad). `deny` is yes or no, on a
  pretool rag only; any other value, event or action is bad.
- Match: a note with `intent` hits only a Bash call whose description is not empty and matches it. At pretool a Bash
  call's query is its description, a space, then its command (no description: the command alone); a failure's query is
  still its error. The counter's key text (`key input`) stays the command.
- Act, a rag with `deny yes` whose pick holds a key: when no deny is chosen yet and the deny does not pass (passes: no
  turn read, or a recall or scout after the last same-key call), Deny names each key with its head's first line cut to
  200 bytes, joined by ` | `, and the row's action is `deny` with `found=`. When it passes it is silent: no deny, no
  keys said, no row. With no key passing it is any rag's: the miss when set, else nothing, a `rag` row with `found=0`.
- The hook reads the description from a Bash call's input, gives each found key its value as its head, and reads the
  turn when a hit is a deny or a deny rag.

## notin (docs/hooks.md, "notin")

- Parse: `notin` is a pattern in the gates' input form, any event, as `in`; one that does not compile is bad and keeps
  the note off.
- Match: a note matches only when `in` is unset or matches the text AND `notin` is unset or does not match it. It is
  the one matcher, so the event, its counter moves and a deny's look back for the last same-key call all agree: a
  skipped call moves nothing, says nothing and writes no row.

## actor (docs/hooks.md, "actor")

- Parse: `actor` is `any`, `main` or `sub`, on any event; absent is `any`. ParseActor reads the word; any other value is
  bad (the `/actor` key is named, the note stays off), as for `match` or `lift`.
- Match: ActorActs, a pure T, takes the note's actor and the event's agent id and answers whether the note acts. `any`
  acts always. `main` acts only when the agent id is empty. `sub` acts only when the agent id is not empty. Match asks it
  beside the event check, so a note it refuses is as a note that did not match: no counter move, no say, no deny, no
  HookOn row. The hook gives it the hook input's `agent_id` as MatchIn.AgentID; a prompt or stop event carries none, so
  it is the main thread's. A subagent's PreToolUse, PostToolUse and PostToolUseFailure calls carry `agent_id`
  (PostToolUseFailure checked live); PermissionDenied and SubagentStop carry it when Claude Code sends it (not checked
  here). A `substop` note with `actor main` acts only if SubagentStop arrives without `agent_id`.
- A note without `actor`, or with `any`, answers byte for byte as before. A subagent's calls still count into the
  session's counter for a note without `actor` or with `sub`.
- PROMISE: a note with `actor main` never acts on an event that carries an agent id, and acts exactly as before on one
  that does not.
- DEFERRED: no value names a particular subagent type or id; a deny's look back over the turn (`lift`) is not filtered by
  actor.

## entry (docs/hooks.md, "entry")

- Parse: `entry` is `any`, `cli` or `sdk`, on any event; absent is `any`. ParseEntry reads exactly those three words; any
  other value is bad (the `/entry` key is named, the note stays off), as for `actor`.
- Match: EntryActs, a pure T, takes the note's entry and the event's entrypoint and answers whether the note acts. An empty
  entry or `any` acts always. `cli` acts only when the entrypoint has the prefix `cli`. `sdk` acts only when it has the
  prefix `sdk`. Any other entry does not act. Match asks it beside the actor check, so a note it refuses is as a note
  that did not match: no counter move, no say, no deny, no HookOn row. The hook gives it the session's
  CLAUDE_CODE_ENTRYPOINT (locally) or the `entrypoint` field of POST /hook (server path) as MatchIn.Entrypoint, on
  every event.
- PROMISE: an empty or other entrypoint is unknown: `cli` and `sdk` notes do not act on it. A note without `entry`, or
  with `any`, answers byte for byte as before.
- DEFERRED: no per-value list beyond the two prefixes; a new entrypoint word counts as unknown until it is named. Claude
  Code's other entrypoints (an IDE or desktop session, for example) are unknown to cli and sdk today, so a cli note does
  not act there: check the session's real CLAUDE_CODE_ENTRYPOINT before relying on a cli gate. A word that merely starts
  with cli (e.g. client) counts as cli.

## max (docs/hooks.md, "max")

- Parse: `max` is a base-10 integer from 1 to 1000000000, on any event, on a reading note (say, deny, rag, block, push);
  absent is no bound. A word, 0, a number over 1000000000, a `max` below `count`, and a `max` on inc, dec, reset or pop
  are bad with the key `/max`; a `max` on attention or kind is bad with the key `/action` (as `count`): the note stays off.
- Match: a note with `max` needs its own counter, as a counted note: with no session id it has none and passes.
- Act: the hit's count is the one `count` reads (CountIn: the window's, the count before the write with `before`, else the
  whole total). With `max` M the hit acts only when count <= M; with `count` too, N <= count <= M. A hit held back is as a
  hit whose count is short: no say, no deny, no row. A note without `max` answers byte for byte as before.
- Without `count`, `max N` includes a count of 0 (a note whose counter is 0 or absent acts); `count 1` with `max N` is the
  "first N times" form.
- PROMISE: a note with `max` N never acts on an event whose count is over N, and acts exactly as before when `max` is
  absent.
- DEFERRED: two parallel prompts of one session may both read count 1 (the two-transaction limit `before` documents);
  an older binary marks a `/max` note bad and keeps the inc note running:
  nothing is said.

## match command (internal/shellwords/command_words.md)

- `hook/on/<event>/<name>/match` = `input` (the default) or `command`; any event that has a tool (pretool, posttool,
  denied); any other value, or `match` on an event with no tool, is bad (the `/match` key is named, the note stays off).
- `input`: `in` and `notin` read the text they read today (know.ToolText: a Bash call's command, another tool's input
  JSON). A note without `match` answers byte for byte as before.
- `command`: `in` and `notin` read the Words of the call's shell command (shellwords.Words: the words the shell runs,
  quoted text, comments and heredoc bodies left out). A call that has no shell command (a tool other than Bash, or a
  Bash input with no command) never matches a `command` note: a guard of commands has no command to judge there.
- Only what `in` and `notin` read changes. The counter's key text, the hash, the rag's query and a deny's look back at
  the turn stay as they are (the look back calls the same matcher, so a call it counts is one the note matched).
- PROMISE: a note with `match command` matches a Bash call only when its `in` (or no `in`) holds and its `notin` does
  not, over the Words of the command. Without `match`, or with `match input`, every note answers exactly as before.

## lift (a pretool deny's way out)

- Parse: `lift` is `recall` (the default) or `never`, on a pretool note whose action is `deny` only; any other value, a
  rag note (`deny yes` included: a rag's deny keeps passing on a recall), or another event is bad.
- Act: a deny with `lift never` never consults passes(): no recall in the turn, and no turn read at all, lets it
  through. Match's free check still wins: a call that only turns hook notes off, or is itself a recall, is never
  refused. A note without `lift` answers as before.
- `lift never` still obeys the note's count, window and when (they decide whether the hit acts; lift only decides
  whether an acting deny can pass).
- DEFERRED: `lift read PATTERN`, a deny lifted only by reading one named note.

## block (docs/hooks.md, "block at stop")

- Parse: `action = block TEXT` reads at `stop` only, with a TEXT; at any other event, or with no TEXT, the action is bad.
  `answer` and `notanswer` are stop's only (compiled as `in`: case-insensitive, per line); `tool` is taken at stop too.
  At `substop` all three are bad. `match`, `lift`, `intent`, `deny` stay what they were (a call's own).
- Match: at stop, `tool` holds when ANY name in MatchIn.Tools (the turn's main-thread calls since the person's last
  prompt; a subagent's calls are in its own transcript, not there) matches the whole-name pattern; no call, no match.
  At every other event `tool` reads the call's own name as before and Tools is never read. Then `answer` must match
  MatchIn.Answer (a line of it), `notanswer` must not; then `in`/`notin` over the turn's prompt as before. An empty
  answer matches no `answer` and no `notanswer`: a note with only `notanswer` acts on it.
- Act: a block hit that acts (count, when, as any reading note) gives ActOut.Block = `chatlog <hooks>on/stop/<name>:
  TEXT` (TEXT filled as say's), unless ActIn.StopHookActive or an earlier block (by name) already gave it: then it is
  skipped and is no row. A block that gives the reason is one Fired row (action block).
- The hook: the gates first; a gate's block makes the stop one already blocked for the notes (StopHookActive), so one
  reason goes out; else the note's Block goes out in the gate's `decision: block` shape. The answer is Claude Code's
  `last_assistant_message` when it sends one, else know.TurnOf's TurnOut.Answer (the text blocks after the turn's last
  tool call). The turn's tool names (MatchIn.Tools) are store.TurnTools: this session's tool rows since its last
  UserPromptSubmit row, which this hook wrote before Stop; the transcript's turn only when the store has no prompt row
  for the session, the tools piece is off, or the read fails. Not the union: a lagging transcript would add an older
  turn's call. The rows carry no agent: a subagent's calls count there.
- DEFERRED: block at substop; a check that all of several lines exist in one note (one note per line instead).

## attention (docs/hooks.md, "attention (action), mode log|block")

- Parse: `action = attention` with no text reads at `prompt` and `stop` only; at stop its Mode is `log` unless `mode`
  says `block`. `mode` is taken at stop only and only on an attention note (any other word or note: bad). An attention
  note with `count`, `window`, `before = yes` or `when` is bad: it reads no counter.
- Match: an attention note matches as any note (in, notin, tool, answer at stop) and gets no counter key.
- Act: with ActIn.Attention nil (the hook did not read the rows or the notes) the note does nothing and is no row. At
  prompt it says Attention, a new line, Neglected; its row's count is len(Top). At stop, when StopHookActive, nothing;
  else attention.Check of ActIn.Answer: nothing missing is a row `attention` count 0; something missing in mode block,
  with no earlier block by name, gives ActOut.Block (`chatlog <hooks>on/stop/<name>: attention lines missing or wrong:
  <missing joined by ", ">. Expected:` the two lines) and a row `block`; else a row `attention-miss`; count = len(missing).
- The hook (internal/hook/attention.go): reads `attention/` notes (ParseNotes, bad keys named at the prompt), the
  session's rows (store.AttentionRows with attention.Marks; none for an empty session id), adds the running event's row
  (a prompt's text; a stop's answer), then FromRows, Score, Lines. A read that fails: nil and the error for the log.

## kind (docs/hooks.md, "kind (action), mode log|block"; internal/stopkind/stopkind_words.md)

- Parse: `action = kind` with no text reads at `stop` only; its Mode is `log` unless `mode` says `block`. `mode` is taken at
  stop only and only on an attention or a kind note (any other word or note: bad). A kind note with `count`, `window`,
  `before = yes` or `when` is bad (key action): it reads no counter.
- Match: a kind note matches as any note (in, notin, tool, answer at stop) and gets no counter key.
- Act: with ActIn.Kind nil (the hook did not judge: the turn or the links were not read) the note does nothing and is no
  row. When StopHookActive, nothing (the answer is not judged twice: this is the "once"). Else count = Kind.Count: no
  Reason is a row `kind` count 0; a Reason in mode block, with no earlier block by name, gives ActOut.Block (`chatlog
  <hooks>on/stop/<name>: <Reason>`) and a row `block`; else a row `kind-miss` (log: the row is the verdict, the stop
  passes).
- The translator (internal/hookon/translate.go, kindOf): a nil stopkind.Out stays nil; Count is Out.Count; Reason is
  Out.Reason only when Out.Block, else "".
- The hook (internal/hook/stopkind.go): reads the turn through turnOf (the transcript's turn, as a deny does; a turn not
  read, or an error: nil and the error, never a block on a turn not read), turns its calls into stopkind.Call (kindCalls:
  a tool named `...__kv_read` reads its `keys`, `__kv_write` its `set` keys and `del`, `__kv_link` its `add` links; any
  other call, or an input that does not parse, is its tool name only), splits the answer (stopkind.Split), reads the
  solutions of each problem key (kindSolutions) and calls stopkind.Judge.
- The solutions: the edges out of the key and into it whose relation is solved_by (fixed_by too) name the solutions (the
  object, or the subject of an in edge); each once, with its note's first line, its time and its edge count. A rag reads
  the out edges only (ragSolved); the kind check reads both, because a solution is as often written from the solution to
  the problem. Both share the edges, the targets and the notes reads (solEdges, solRefs, solNotes in internal/hook/hookon.go).
- DEFERRED: a problem key of a used project or a global note is read under its normalised key in the hook's project
  (stopkind.Norm cuts `global/` and `@label`).
