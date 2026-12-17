# Hooks

`chatlog install` wires one command per event into Claude Code's `settings.json`:
`<path>/chatlog hook <Event>`, timeout 10 s, matcher `*` on the two tool events. Each run reads the event's JSON on
stdin, writes the SQLite file in the data dir itself (no MCP needed; a server on the socket takes it first, below), prints the context to inject, if any, as
`{"hookSpecificOutput":{"hookEventName":...,"additionalContext":...}}`, and exits 0 whatever happens: a failure goes to
`hooks.log` in the data dir. Its own budget is 3 s and it waits at most 1 s for the server's write lock; a row the
database still refuses goes to `spool.jsonl` in the data dir and the next hook writes it, so a lock costs a delay, not a
record.

Every stored text is redacted by shape first, then cut to `hooks.max_field_bytes` (default 2000) on a rune boundary with
a `…[+N bytes]` marker. `chatlog events` shows the records; `hooks.off` in `config.json` turns pieces off (named below).

**Forwarded to the server**: when `CHATLOG_SOCKET` (or the default socket) answers, `chatlog hook
<Event>` reads stdin whole and sends it as `POST /hook` `{event, input, project, know_hook, entrypoint}`. The server runs
the same `hook.Run` on its own store and answers `{out}`; the client prints `out` and is done. So a fleet host's hooks
land in the one store the server owns, as if the session were local: errors, `NEW` lines and counters are the server's.
- The project is resolved on the CLIENT from the event's `cwd` (CHATLOG_PROJECT, else the root commit, else `path:<root>`),
  then settled against the server's root cache (`GET /project?name=&root=`, its own 500 ms bound before the hook budget), so
  a repository whose history was replaced keeps the key the CLI uses; it is sent as `project`, and the server does not
  resolve paths it may not have.
- Fail-open: no socket, a refused dial, 404 (an older server without `/hook`), 400 (an input that is not a JSON object), or
  the connection closed before an answer: the client runs today's local path on the same bytes (its own `CHATLOG_DIR`).
  An answer that took too long or a 500 after the server had it: the client logs `forwarded, no answer` to its
  `hooks.log` and does NOT run the event again (no double row). Kept on purpose: an EOF after the send falls back locally,
  so a rare double row beats a lost one.
- Bounds: the client's budget is 3 s; the server runs a forwarded hook in at most 2/3 of it (`context.WithoutCancel`, so a
  client that hangs up does not cut a half-written row), the request body is capped (64 MiB + 1 MiB) and unknown fields are
  refused.
- Guard: before `hook.Run` the server blanks every `transcript_path` / `agent_transcript_path` (keys case folded) that its
  own `--source` list does not cover (`ingest.Covers`: symlinks resolved, a regular file, a source pattern) and logs each
  to its `hooks.log`: a client can not make the server read an arbitrary file. A panic in the handler answers 500.
- The server's `config.json` (hooks.off, budgets) and its idle timer govern a forwarded hook, not the client's.
- Not built: Pre and Post of one call split between stores leave half rows; no concurrency cap on `/hook`.
- Measured (real binaries, scratch dirs): PostToolUseFailure through the socket printed `NEW: no memory holds
  this error`, the server's counter `counter/hook/fail/...` rose to 2 under the client's project (the repo's root commit),
  the client's data dir stayed empty; with no socket the same event ran locally. Latency: forwarded 40-51 ms, local
  42-63 ms. A `/dev/zero` transcript path: 200 in 6 ms, server RSS 26 MB, nothing ingested, logged.
- Fleet: hooks on a fleet host forward to the server their `CHATLOG_SOCKET` names (a tunnelled socket); install with the
  host's hooks on only after this version is installed on both ends.


**Named sessions** (docs/session.md): after the event is handled (forwarded or local), `chatlog hook` runs a
session part in the hook process itself, the only place that has the session's `$TMUX_PANE`. Outside tmux, in a
non-interactive child (`CLAUDE_CODE_ENTRYPOINT` sdk-*) or with a `$TMUX_PANE` that is not a pane id it does nothing.
SessionStart records the tmux session name -> session id under `<data dir>/session/` (for `chatlog session restore`);
Stop types `/compact` when `chatlog compact-now` left its marker; PreCompact with `hooks.compact` = `clear` blocks the
compaction: the hook exits 2 with the reason on stderr and types the clear command (the text `clear-command`, `/clear`), then the resume command (the text `resume-command`, none by default: nothing). With `hooks.compact`
unset PreCompact is what it was. The part never changes what the hook printed; each tmux call is bounded at 2 s.

| Event | Records (table `events`) | Injects | Pushes the transcript | Cost, measured |
|---|---|---|---|---|
| SessionStart | a row with `source` (startup, resume, clear, compact) | `recall`: the wake digest (`chatlog wake --kind compact` after a compaction, `clear` after /clear, `start` otherwise): the first-class rule, the notes, the latest exchanges with their tool calls, the fetch calls; capped at `hooks.wake_bytes` (24000) | yes, before the digest is made | ~20 ms + the digest's reads |
| UserPromptSubmit | a row with the prompt | `time`: `now <UTC> UTC \| <local> <zone> \| previous prompt 3m12s ago \| CHATLOG AND ITS MCP ARE A FIRST CLASS TOOL...` (the rule's first line); then `notes` (the `hook/prompt/*` lines), the last turn's misses (`check`), the `context` meter, and `prompt` (notes found by the words, situations the words name) | yes: the previous turn closes | ~20 ms, plus the turn's read; ~60 ms with the search |
| PreToolUse | `tools`: opens the call's row: tool name, `tool_use_id`, start, input; `karma`: a `Situation` row per situation recognised, a `SituationKey` row per linked note printed whole | `karma`: the situation, its rules by key, a linked library once a session, the linked notes whole (below), in the text `situation-call`; `gate`: a refusal (`permissionDecision: deny`) or a reminder, only when a note turned a gate on (docs/gates.md); else nothing | no | ~20 ms; ~40 ms with karma |
| PostToolUse | `tools`: closes that row: `duration_ms`, output (a row of its own when PreToolUse left none) | `time`: `now <UTC> UTC \| call started HH:MM:SS <zone>, took N.NNN s` | no (see below) | ~20 ms |
| PostToolUseFailure | the same as PostToolUse for a call that failed (a Bash exit not 0, a refused permission, an interrupt): the row closes with the `error` text | as PostToolUse | no | as PostToolUse |
| PermissionDenied | auto mode's classifier refused a call (it never runs): its row closes with `[denied: <reason>]` (the reason starts with the refusing rule in brackets; a call that names a dotenv file keeps the dotenv marker), or a row of its own when PreToolUse left none | nothing, ever: the event takes no context (Claude Code 2.1.309 reads only `retry`, and chatlog never asks for one); a `denied` note's say is owed to the next hook (below) | no | as PostToolUse |
| Stop | a row; `check`: a `Check` row with what the turn missed | `gate`: a block once (`decision: block`) when the recall gate is on and the turn answered a question with no recall; a `stop` hook note with `action = block` blocks once too, when the gate does not (below, "block at stop"); a `pop` note blocks with the agent's next unacked step, again after each ack (below, "pop PREFIX"); else nothing | yes: the turn's answer | ~20 ms + the turn's read; in tmux with a compact-now marker, `/compact` typed after `compact_delay` (session part) |
| SubagentStop | a row | nothing | yes, and the subagent's own transcript | as Stop |
| PreCompact | a row with `trigger` (manual, auto) | nothing; with `hooks.compact` `clear` inside tmux: blocked (exit 2, the reason on stderr), the clear and resume commands typed (session part) | yes: nothing is lost to the compaction | as Stop |
| SessionEnd | a row with `reason` | nothing | yes | as Stop |

**Pushing the transcript** (`ingest`) is the server's own idempotent step: read the file from its cursor, upsert each
exchange by the uuid of its opening message, move the cursor, all in one transaction, so two readers at once (a hook and
the server) double nothing. It runs once a turn, not at every tool call, because each read rebuilds the open exchange and
re-indexes its whole text: measured 150 ms for a turn of a few MB, against ~20 ms for any hook without it. The tool
rows already hold each call as it happens. A hook reads at most 8 MB of one transcript: a larger backlog (a transcript
from before the install, a huge turn) is left to the server's next scan or `chatlog ingest --all`, so no hook waits on it.
Vectors are made later by the server, only when an embedder is configured.

**A dotenv file** (`.env`, `.env.local`, `.envrc`, `prod.env`, ... named anywhere in the tool's input, also inside a
shell command after a space, a quote, `/`, `=`, `<`, `>`, `,` or `:`) keeps only its name: not the command, not what
was written, not what was read.

**Tool calls in the history**: besides the `events` rows, each exchange pushed from the transcript keeps every tool call
as `[tool Bash 09:00:01Z 2.5s error]` with its input and output, the time and duration read from the transcript's own
timestamps; `chat_get`, `chat_tail` and the wake digest show them.

**What is not recorded by the hooks**: the model's thinking (not in the transcript either). A hook that misses its 3 s
budget records nothing for that event (logged); the transcript ingest at the turn's end still holds the turn's text.

Costs were measured on Linux with a 27 MB transcript already ingested (wall clock around the whole process, 3 runs each, warm cache); a cold start of the
binary adds a few ms.

**Knowledge pieces** (`notes`, `prompt`, `karma`, `check`, `context`; the rules live in the notes, see docs/playbook.md,
"Knowledge in kv"): `notes` and `prompt` and `context` add to the prompt's context, in the order time, notes, last
turn's misses, context, recall; `karma` adds to `PreToolUse` when a tool call fits a situation's signature (and writes a
`Situation` row per recognition, a `SituationLib` row when a library is printed); `check` at `Stop` audits the turn and stores its
misses in a `Check` row, printed at the next prompt and then cleared by an empty row. Only `prompt`'s search by meaning
needs the server: the call has a budget of 1.5 s and is skipped, and logged, past it or when the server is down. Measured
on a 64-core Linux host, wall clock around the whole process, p50 of 40 to 100 runs, a data dir with 3900 notes of
which 300 situations with a signature each, the server running with an embedder stand-in that answers at once (a real
embedder adds its own time):

| Run | p50 | p95 |
|---|---|---|
| PreToolUse, karma off | 27.6 ms | 30.2 ms |
| PreToolUse, karma on, no situation fits | 39.1 ms | 42.6 ms |
| PreToolUse, karma on, one fits | 39.0 ms | 48.5 ms |
| Stop, check off (ingest off) | 27.5 ms | 29.7 ms |
| Stop, check on, a 56 MB transcript | 30.1 ms | 32.6 ms |
| UserPromptSubmit, prompt piece off | 35.7 ms | 44.8 ms |
| UserPromptSubmit, all pieces, search answered | 59.7 ms | 64.2 ms |

Karma's cost is reading the situations shelf and compiling its patterns at each call: about 11 ms at 300 situations, in proportion to
their number (a team's own library is a few dozen). The check reads the transcript from its end, 128 KB at a time, and
stops at the last prompt the person typed.

**Karma's linked notes, whole**: when a situation matches, every key linked to it under the knowledge role's prefixes or
the tools shelf (or their `global/` forms; none set: none) is printed with its value and its body (a body past 2000 bytes is cut with
`[body cut: kv_read <key> full 1]`), as one block after the situation lines and libraries: `linked notes, whole (each
once a session while its value stands):` then `<key>: <value>` and the body under it. Each printed note is a `SituationKey`
row with input `<key>@<12 hex of sha256 of value and body>`: the same session with the same value gets the name only
(the `rules:` list still names every linked key); a changed value, or a new session, prints it again; a call with no
session id prints names only. `hooks.karma_bytes` in `config.json` (default 8192; 0 or missing is the default; a
negative is refused) caps the printed notes: one past it is named with `kv_read keys [...] full 1` and not recorded, so
it comes at the next match. Other linked keys stay names. A linked key that names a library (`<library_legend><n>`, or `<library><n>` with no legend) brings every note under `<library><n>/`, once a session. An older chatlog reads `config.json`
strictly and refuses a key it does not know: set `karma_bytes` only once every chatlog reading that file knows it.

**New global knowledge at each prompt** (piece `knowledge`): a session without a channel (`claude -p`
fleet agents; docs/channel.md says what knowledge is and how the server writes it) hears each new piece of global knowledge
once, at its next prompt, after the other prompt parts:
```
new global knowledge since your start:
knowledge: <key> - <head>
...                      (at most 10 lines, each key once, the first wins)
and N more: kv_read changed_since <RFC3339 UTC at of the first line printed>
```
- The lines are the server's knowledge lines in `<data dir>/queue-events.jsonl`, through the channel's own translator
  (`channel.Translate` with the knowledge filter): an island's line only when the project's wake follows its node.
- Cursor: `<data dir>/know-cursor/<session_id>`, a byte offset into the events file, written whole (temp file + rename).
  SessionStart with none sets it to the file's end (nothing from before the start); a resume or compaction keeps it; a
  prompt with none (the hook installed mid-session) sets it and prints nothing; SessionEnd removes it. It moves only past
  finished lines and only after the text is made; a failure prints nothing, keeps it, and goes to `hooks.log`. A session id
  of other characters than letters, digits and `-` (or past 128) has no cursor: nothing is printed for it.
- Switch `CHATLOG_KNOW_HOOK`: `auto` (or unset) is on only when `CLAUDE_CODE_ENTRYPOINT` starts with `sdk` (claude -p says
  `sdk-cli`; an interactive session says `cli` and hears the same lines through its channel); `on` (1, true, yes) on;
  `off` (0, false, no) off; another word is off with a `hooks.log` line at each call. `hooks.off: ["knowledge"]` turns it
  off too, but an older chatlog refuses a `config.json` naming a piece it does not know: use the variable while one runs.
**The project of a hook**: the rules a hook reads (the hooks, situations and library shelves) and the notes it prints are those of the session's project (the repository of its `cwd`, or `CHATLOG_PROJECT`) and the global ones (`global/`), so one project's karma does not fire in another. The project is found from the `cwd` by the nearest `.git`; the root commit is looked up once per repository and kept in the data dir (walking the history of a large repository takes seconds), so a hook pays two small lookups: `PreToolUse` with karma off measured p50 24 ms, p95 26.5 ms on a Linux host, a git working directory, cache warm.

## Hook notes: `hook/on/<event>/<name>`

Why: hooks configurable from memory, one generic note-driven mechanism (not another hard-coded gate),
for experiments; the first use is the fail rule below. A note does what a script hook would, and is a `kv_write`.

- `hook/on/<event>/<name>` = `on` | `off` (off until on; a value that is neither, a parameter it does not have, a
  pattern that does not compile, a number out of range, or an action the event cannot take keeps that note off and is
  named at the next prompt in `kv rules NOT read`, as the gates are). `<event>`: `prompt` (UserPromptSubmit), `pretool`
  (PreToolUse), `posttool` (PostToolUse and PostToolUseFailure), `denied` (PermissionDenied), `stop` (Stop), `substop`
  (SubagentStop). `<name>`:
  `[a-z0-9-]`, 1 to 32. Project notes and `global/` ones are read as the gates' are (the project's own wins).
- Parameters, `hook/on/<event>/<name>/<param>`, each optional:
  - `tool`: a pattern over the whole tool name (the gates' tool form); default any tool. Tool events, and `stop`: there
    the note acts only when the turn called a tool whose name matches (below, "block at stop").
  - `in`: a pattern, case-insensitive, per line (the gates' input form), over the Bash command, any other tool's input
    JSON, the prompt (`prompt`), or the turn's prompt (`stop`, `substop`); default any.
  - `notin`: a pattern in the same form as `in` (case-insensitive, per line, over the same text); a call or prompt
    with a line it matches skips the note: no counter move, no say, no deny, no rag, no push, no pop. Default none. Go RE2 has no
    negative lookahead, so "this, except that" is `in` plus `notin` (below, "notin").
  - `answer`: `stop` only: a pattern, case-insensitive, per line (the gates' input form, as `in`), over the turn's last
    answer; the note acts only when a line matches. Default any.
  - `notanswer`: `stop` only: a pattern in the same form; the note acts only when NO line of the answer matches.
    Default none (below, "block at stop").
  - `match`: tool events only: `input` (default: `in` and `notin` read the text above) or `command` (they read the
    command words of a Bash call: quoted text and heredoc bodies are text, not commands; below, "match command"). A
    call with no Bash command never matches a `command` note.
  - `lift`: a pretool deny only (not a rag): `recall` (default: a recall or a scout in the turn after the last call of
    the same key lets the call through) or `never` (the deny refuses every call it matches; below, "lift never").
  - `actor`: `any` (default), `main` or `sub`, on every event: `main` = the note acts only on an event whose hook input
    carries no `agent_id` (the main thread's calls, and every prompt and stop event); `sub` = only on one that carries
    one (a local subagent's PreToolUse, PostToolUse and PostToolUseFailure call carries it, PostToolUseFailure checked
    live; PermissionDenied and SubagentStop carry it when Claude Code sends it, not checked here; below, "actor"). Any
    other value is bad.
  - `entry`: `any` (default), `cli` or `sdk`, on every event: read from the session's `CLAUDE_CODE_ENTRYPOINT`. `cli` = the
    note acts only when the entrypoint starts with `cli` (an interactive session); `sdk` = only when it starts with `sdk`
    (`claude -p`, an SDK run). An empty or other entrypoint is unknown: `cli` and `sdk` notes do not act on it. Any other
    value is bad (below, "entry"). `entry` and `actor` combine: both must act.
  - `out`: `posttool` only: a pattern over the result text (a failure's `error` text); default any.
  - `err`: `posttool` only: `yes` (the call failed: PostToolUseFailure), `no` (it did not: PostToolUse), `any` (default).
  - `key`: what the counter is kept by: `input` (default: the text `in` is matched against, whitespace runs made one
    space, trimmed), `tool` (the tool name), `none` (one counter per session), `similar` (the error on a failure, else the
    matched text, with what changes between runs of one cause taken out: below).
  - `counter`: the name whose counter this note reads and moves; default its own. Two notes of one name under two events
    share one counter, as `posttool/fail` and `pretool/fail` below.
  - `count`: N, 1 or more: the note acts only when the counter for this key is N or more.
  - `max`: N, 1 to 1000000000, on a reading note (say, deny, rag, block, push): the note acts only when its count
    (the one `count` reads: the window's, the count before the write with `before`, else the whole total) is N or less;
    with `count` too, both hold. Bad on inc, dec, reset and pop (key `/max`), on attention and kind (key `/action`),
    and below `count` (below, "max").
  - `window`: DUR, a Go duration from 1s to 720h, on a reading note (say, deny, rag): its count is the number of events
    of its counter's key in the last DUR by the hook's clock, not the whole total (below). Bad on inc, dec and reset.
  - `minscore`: a rag note only: the least score a key is said with, 0 to 1; default 0.70 (below).
  - `miss`: a rag note only: TEXT said when the rag acts and no key passes (`{count}`, `{key}` as in say).
  - `intent`: `pretool` only, Bash only: a pattern, case-insensitive, over the call's `description` (the 5-10 words
    Claude Code sends with a Bash call); a call with an empty or absent description does not match a note that has it,
    nor does any other tool. Default any.
  - `deny`: `yes` | `no` (default), on a `pretool` `rag` note only (elsewhere bad): when the rag's best key passes
    minscore the call is refused with the keys it found and their heads (below, "rag at pretool"); else it passes.
  - `action`: `say TEXT` (added to the event's context) | `deny TEXT` (`pretool` only: the call is refused with TEXT,
    until a recall tool or an agent of the `gate_helper` role ran in the turn after the last call of the same key; the act
    gate's recall pattern and that role) | `inc [KEY]` | `dec [KEY]` | `reset [KEY]`. Without KEY the note's own counter
    `counter/hook/<counter>/<session>/<16 hex of sha256 of the key>`; with KEY that kv key (any shape, docs/kv-counter.md).
    TEXT may hold `{count}` (the counter) and `{key}` (the key text, cut to 200 bytes).
    `rag [PREFIX ...]`: a reading action (as say, with count and window): it searches memory with the failure's
    similar text (at `pretool`: the call's own text, below) and adds at most 3 KEYS, never a value or a body (below; at
    `pretool` with `deny yes` the found keys' heads go into the refusal). `deny` is pretool's only; `err` posttool's only.
    `push PREFIX`: `posttool` and `denied` only, a reading action (as say): the failure or the denial itself becomes one
    item of the kv queue `PREFIX/<session8>`, for a reader to claim (below, "push PREFIX").
    `block TEXT`: `stop` only: the turn's end is refused once with TEXT (`{count}` and `{key}` as in say; below,
    "block at stop").
    `pop PREFIX`: `stop` only: the agent's plan, the kv queue PREFIX (`{agent}` in it filled from the event), is read
    with the agent's cursor and the turn's end is refused with its next unacked step, again after each ack (below,
    "pop PREFIX").
- One event, in this order: the matching notes are found; every `inc`, `dec` and `reset` of them is one kv write (one
  transaction, docs/kv-counter.md); then each `say` and `deny` note's `count` is read after it; the `say` texts are joined
  in name order after the event's other context; the first `deny` by name wins. Each note that acts is one row in
  `chatlog events` (event `HookOn`, tool `<event>/<name>`, input the action, the key's hash and the count).
- Never locked out: a `kv_write` that only turns `hook/on/` notes off or deletes them is never refused by a note (a gate
  or a hook note). The store is not a note: it refuses a delete of a `hook/on/` note while its parameters (`.../action`,
  `.../tool`) stay, and any delete under a lock (docs/kv-lock.md section 4); turning a note off is `set off`, which passes,
  and a whole note goes with its parameters in one write. A read
  or a write that fails is logged and the call passes; a session id that is not `[A-Za-z0-9-]{1,64}` has no counter and
  its counted notes pass. No `hook/on/` note on: every hook answers byte for byte what it did (the PreToolUse read of
  the situations shelf and `<hooks>gate/` also reads `<hooks>on/`; the other events read `<hooks>on/` once).
- PostToolUseFailure: Claude Code (2.1.309 checked) sends a failed call (a Bash exit not 0 among them) to this event, not
  to PostToolUse, with `error`; `chatlog install` wires it and its row closes the call with the error text. A call the
  person stopped (`is_interrupt`, Esc) is no failure of its own: no note sees it. An install made before this event was wired lacks
  the event until `chatlog install` runs again (`chatlog doctor` names it); an older binary given the event logs
  `unknown hook event` and answers nothing.
- Decided in the code: a `count` or `max` on `inc`/`dec`/`reset` makes the note bad (the count is read after the one
  write); a `reset` and a move of the same key in one event: the reset wins; a reset of a counter that is 0 or absent
  writes nothing and logs nothing; a KEY the kv would refuse (6 segments, a space) makes the note bad; a `deny` never hits
  a recall tool or an agent start of the `gate_helper` role (the way out it asks for) and such a call is never the "last
  call of the key"; the recall pattern is the act gate's default and the agent type the role (`hook/gate/act/recall` does not change them); a deny
  reads `chatlog hook/on/pretool/<name>: TEXT` (the hooks prefix, `hook/` by default) and its row closes `[refused by chatlog hook/on/pretool/<name>]`; a call a
  gate refused reaches no note; a deny passes when no turn can be read: no transcript turn and no hook rows of the
  session (as the gates do; where the turn is read from: docs/gates.md).
- Known limits (found in review, not fixed): the counter write is not spooled (a lock held past the wait loses that
  event's moves, logged); the counter write and the `HookOn` row are two transactions; a write the store refuses (a
  counter that holds text) drops the event's notes, the call passes; a hook event delivered twice counts twice; a
  subagent's calls still share the session's counter (its deny reads its own turn), and `actor = main` keeps a note off
  them; `out` on PostToolUse is matched against the response's text as JSON (`stdout`, `stderr` fields), on
  PostToolUseFailure against the `error` text; deleting a parameter note (`/count`) counts as a turn-off write though it
  can make a deny stricter; the extra `hook/on/` read on events with no note is not measured yet.

An example configuration (the words are the note author's, not chatlog's): a failure counter as notes:

```
hook/on/posttool/fail = on            /tool = Bash   /err = yes   /action = inc
hook/on/posttool/failsay = on         /tool = Bash   /err = yes   /counter = fail   /count = 2
                                      /action = say fail x{count}: look this error up before the next try
hook/on/posttool/failok = on          /tool = Bash   /err = no    /counter = fail   /action = reset
hook/on/pretool/fail = on             /tool = Bash   /count = 3
                                      /action = deny fail x{count}: this command failed {count} times; search the history for the error first
```

A repeated failure answered with what memory holds about it, or told it holds nothing (rag, key similar, window, miss):

```
hook/on/posttool/failsim = on    /tool = Bash   /err = yes   /key = similar   /action = inc
hook/on/posttool/failrag = on    /tool = Bash   /err = yes   /key = similar   /counter = failsim
                                 /window = 1h   /count = 4   (more than 3 in an hour)
                                 /action = rag notes/ fixes/
                                 /miss = you keep failing here ({count} times): nothing in memory holds this error
                                         yet (an example text)
hook/on/posttool/testfail = on   /tool = Bash   /err = yes   /in = \b(go|cargo)\s+test\b|pytest|npm\s+test
                                 /key = similar /counter = failsim   /count = 2   /action = rag notes/
```

A denial answered at the next hook (the event itself takes no context):

```
hook/on/denied/ask = on          /action = say the classifier refused this call: ask the user now, do not work round it
hook/on/denied/why = on          /out = Irreversible   /action = rag rule/ lesson/
```

A gate for the person's own turn that a local subagent's calls never meet (a made-up note):

```
hook/on/pretool/ownturn = on     /tool = Bash   /in = \brm\s+-rf\b   /actor = main   /lift = never
                                 /action = deny rm -rf: ask the person first
```

Run on the real binary (a temp data dir, its own server, the hook fed real failures; no embedder, so words
only): a git error with a new unknown sha 4 times: nothing 3 times, the miss at the 4th; an `ls` of a missing file in a
new temp dir 3 times with three notes naming it and count 3: `memory x3: known/app-conf-missing
lesson/app-conf-missing-again tool/app-conf`; a `tar` error with only a weak note: no key, the miss; a window of 3 s and
count 2: the second failure 4 s after the first said nothing, a third at once said `(2 times)` while the plain counter
stood at 3; `chatlog kv get counter/hook/failsim/` printed 13, the sum of every increment.

### rag (action), key similar, minscore, miss

- The query: on a failure the error text, made similar (below); an error that is blank or similar to nothing (only
  numbers or ids) falls back to the matched text, for the key too. Cut to 2000 bytes; the similar rule reads at most
  64 KB.
- Similar: a mktemp name becomes `tmp`; a word that starts with `/`, `./`, `../` or `~/`, or a dirs/file.ext word, keeps
  its base name (a subtest `TestA/x` or a package `a/store` stays whole); `:N` and `:N:M` after a word, durations, `0x`
  hex, bare hex of 4 or more with a digit or of 8 or more letters a-f, and every other digit run go; whitespace is made
  one. Three real `go test` failures in three temp dirs give one key; by design `exit status 1` and `127` are one key.
- The search runs only when the note acts (its count holds): by words always (the store's full-text index, once per
  prefix, 30 each), by meaning when the server's embedder answers within 1.5 s (30 notes, 100 when the rag names
  prefixes: the meaning search knows no prefix). A search that fails or runs out is logged and that part is empty.
- One score, 0 to 1, so one minscore means one thing: a meaning hit's cosine (read as the float32 it is); a word hit's
  share of the query's distinct terms its key and head hold, over at least 4 terms (bm25 is relative to one answer and is
  never the score; `Killed` alone scores 0.25 against a note holding it).
- The pick: keys under the prefixes (a `global/` key counts under its bare prefix; a `global/` PREFIX is refused; no
  prefix is every shelf but `hook/` and `counter/`), at or over minscore, each once at its best score, best first, ties
  by key, at most 3; none: the miss, or nothing. When no part of the search answered, nothing is said, not the miss.
- The solutions (internal/hook/ragsolved_words.md): for the picked keys the rag reads their links one hop, as
  `kv_read follow 1` does (`KVEdges`, one read per project the notes live in), keeps the `solved_by` edges (`fixed_by`,
  its older name, is the same), at most 3 per key, and reads each solution's head. It says, in the pick's order, one line
  per solution first, `SOLVED: <problem> -> <solution>: <head>` (the head's first line, cut to 200 bytes; a solution that
  is no note, `chat:<id>` or `repo@sha`, ends at its name; one in another project is `<key>@<label>`), then the keys with
  none as `memory x{count} open: k1 k2` (`memory open: ...` at count 0). When the links could not be read the keys are
  said as before, `memory x{count}: k1 k2 k3`, never called open; a head that could not be read leaves its line
  headless. Either failure is logged and the call passes.
- minscore 0.70 was measured on a live kv (kv_search cosine over real error words): true hits 0.874, 0.763, 0.730, the
  highest false hit 0.670, errors no note holds 0.538 to 0.594; two true hits (0.685, 0.611) fall under it, on purpose:
  a missed key costs a recall the agent can still make, a false key costs trust in every later line. The table is in
  internal/hookon/hookon_words.md.
- The `HookOn` row: `rag key=<hash> count=<n> found=<k>` or `miss ... found=0`.
- Decided: the miss is said when the word search answered though the meaning search did not (the embedder down): a
  failure that repeats is worth saying even when memory was read by words only.

### rag at pretool, deny, intent

Why: sessions write one-liners and inline programs (`python3 -c`, heredoc scripts, shell loops) for jobs a tool they
already have does. A Bash call carries its intent in `description`, which reaches PreToolUse in `tool_input`; before
this, a note matched `in` against the command only and a rag searched with a failure's text only. Now memory can answer
"a tool for this already exists" before the call runs, and refuse it until the session has looked.

- The query at `pretool` is the call's own text: for Bash the `description`, a space, then the `command` (no
  description: the command alone); for any other tool its input JSON. It is made similar and cut as a failure's text is
  (the same rule, the same 2000-byte cut). One rag implementation serves `posttool` and `pretool`; only the query's
  source differs. `in` and the counter key still read the command alone (`key input`), as before.
- `intent PATTERN` (Bash only): the note matches only when the description matches. A call with no description never
  matches a note with `intent`; a note without `intent` matches on `in` (the command) alone, as before.
- `deny yes` (a `pretool` rag only): the search runs as any rag's (words, and meaning when the embedder answers within
  its budget); the pick is the same (prefixes, minscore, at most 3 keys, best first). When at least one key passes, the
  call is refused with
  `chatlog hook/on/pretool/<name>: a tool for this exists: <key>: <head> | <key>: <head> ...: use it, or read a key
  named (kv_read) and run the call again` (each head its first line, cut to 200 bytes; `{keys}` names this list). When
  none passes, nothing is said and nothing is refused (a `miss` text is still said when set). The refusal is lifted as
  `deny`'s is today: a recall tool (the act gate's recall pattern: `kv_read` of a named key is one) or an agent of the `gate_helper` role ran in
  the turn after the last call of the same key. A call no turn can be read for passes (as a `deny` does).
- The `HookOn` row: `deny key=<hash> count=<n> found=<k>` when it refused, `rag ... found=0` when it passed.
- A global PREFIX is still refused on a rag (a `global/` key counts under its bare prefix): `rag tool/` reads
  `tool/<x>` and `global/tool/<x>` both.
- PROMISE: a pretool rag note with `deny yes` refuses a call only when a key under its prefixes scored at or over
  minscore for the call's description and command, and the refusal names those keys with their heads; a call that
  matches nothing passes byte for byte as before; posttool rags search as before.
- DEFERRED, on purpose: the search runs inside PreToolUse (words always, meaning up to 1.5 s), so keep `in`/`intent`
  narrow (the starter note matches only inline-program shapes); no learning of false refusals (a wrong key is lifted
  by reading it, then the same call passes); the tool keys themselves (`tool/<name>` with each tool's usage) are written
  by whoever owns the tools, not by this note; no check that the found tool really does the job.
- The note (the starter set writes it off):
  ```
  hook/on/pretool/toolrag = off   /tool = Bash   /in = <inline program or one-liner shapes>   /action = rag tool/
                                  /deny = yes    /minscore = 0.70
  ```
- Rollback: an older chatlog names `deny` and `intent` bad and keeps the note off.

### notin

Why (an example setup): a guard that refused `tail`, `head` and `sleep` everywhere. Two of its harms are real: a tool's help or
instructions piped into a cut (the session reads a fifth of a manual and guesses the rest), and a local file read by
`tail`/`head` instead of the file reader. But a pipeline that runs on a remote host (`ssh host 'cmd | tail'`) is
legitimate: the file reader cannot reach that host. One pattern cannot say "tail, except after ssh" in RE2.

- `notin PATTERN`: compiled as `in` is (the gates' input form: case-insensitive, `(?m)` per line); matched against the
  same text as `in` (the Bash command, another tool's input JSON, the prompt, the turn's prompt). A note acts only when
  `in` matches (or is unset) AND `notin` does not match (or is unset). One matcher decides both, so every place that asks
  "does this note match this call" (the event itself, a deny's look back for the last call of the same key) agrees.
- A note skipped by `notin` is as a note that did not match: no counter moves, nothing is said, refused, searched or
  pushed, no `HookOn` row.
- A pattern that does not compile keeps the note off and is named at the next prompt, as a bad `in`.
- PROMISE: for the same event, adding `notin` to a note can only make it act on fewer calls, never on more; a call
  `notin` does not match is answered exactly as before.
- DEFERRED, on purpose: `notin` is per line like `in`, so one matching line skips the whole call: a two-line command
  whose first line is `ssh host '...'` and whose second line is a local `cat f | tail` is skipped as a whole (a session
  could hide a local cut behind a first ssh line; the note is a reminder at the action, not a sandbox); no `notout`
  (posttool results) yet; quoted text and heredoc bodies are matched as text unless the note says `match command`
  (below).
- The notes (the starter set writes them off), each `pretool`, `tool = Bash`:
  ```
  helpcut  /in = (instructions|--help|-h|skills)\b[^|]*\|\s*(tail|head|grep|cut)\b
           /action = deny the help is cut: write the whole help into a file and read that file
  cut      /in = (^|[|;&]\s*)(tail|head)\b   /notin = ^\s*(timeout\s+\d+\s+)?(ssh|\S*ssh\.sh)\b
           /action = deny a cut output hides lines: send the output to a file and read it whole with the file reader (a remote pipeline over ssh is allowed)
  sleep    /in = (^|[;&|]\s*)sleep\b
           /action = deny no sleep: run it in the background, or wait on the event
  ```
  A deny lifts as every deny does (a recall, or an agent of the `gate_helper` role, in the turn after the last call of the
  same key), unless it says `lift never`; with `match command` a word inside quotes or a heredoc body no longer fires these
  notes.
- Rollback: an older chatlog names `notin` bad and keeps the note off.

### window DUR

- The moves stay plain incs; the window is how a reading note reads its count: the key's own kv rows (each inc is a row
  with its time), from the row before the first one stamped at or after now-DUR: each row's rise counts, a dec takes back,
  a `0` (a reset) or a delete starts again, never below 0. At most 10001 rows are read (past that the oldest go uncounted).
  No table or column was added; `kv_read sums` and `chatlog kv get` still answer the plain total.
- A row whose time does not read is a logged refusal (the call passes), never a zero time.

### denied (PermissionDenied)

- `chatlog install` wires PermissionDenied with matcher `*`; `chatlog doctor` names an install without it and fails until
  `chatlog install` runs again (as for PostToolUseFailure). An older binary given the event logs `unknown hook event`.
- A `denied` note takes tool, in (the tool's text), out (the reason), key, counter, count, window and the reading
  actions (`push` among them: each denial one queue item, below "push PREFIX"); `err` and `deny` are bad there. Its say (and a rag's line) is owed: kept as a `HookOnSay` row
  `denied at <UTC time>: <text>`, printed once by the session's next UserPromptSubmit, PreToolUse, PostToolUse or
  PostToolUseFailure that finds a `denied` note on, then cleared. Two denials at once lose neither text, two hooks at once
  print it once (each a write transaction; the take reads first and writes only when something is owed). A call that
  names a dotenv file owes its file names, never its command. An owed text older than 12 h is dropped when taken (logged).
- Known limits: Stop and SubagentStop do not print it; an owed text waits while no `denied` note is on; a subagent's
  denial is printed at the session's next hook; a text cut by the size cap drops the oldest lines unlogged.

### before, when
- `before = yes` (a reading note: say, deny, rag): its count is read before this event's write (inc, dec, reset), so a say
  and a reset of the same counter in one event see the count as it stood; refused on a moving note and with `window`.
- `when = COUNTER`: the note acts only while that counter's per-session key (`key none`) is 1 or more after the write;
  needs a session id. Example, the solution reminder: `fixinc` (Bash, err yes, counter fixed, inc), `fixsay` (Bash, err
  no, counter fixed, count 1, before yes, when pending, say `fixed? note the fix`), `fixok` (Bash, err
  no, counter fixed, reset): said once when a command that failed in this session succeeds while a failure is pending.
- Limits: the read before and the reset are two transactions (two parallel successes may both say); an older binary names
  `before`/`when` bad and keeps that note off. Words: internal/hookon/hookon_words.md, "before, when".

### push PREFIX

Why: a failure the hooks see was kept only as a counter (`pending`), so the session had to tell it again, from its own
context, to whoever files it in memory; a classifier's denial was kept only in its call's row (`[denied: <reason>]`),
found by a free-text search. `push` keeps the failure or the denial itself as an item of a kv queue (docs/kv-queue.md);
a reader (an agent, a person, a script) claims each item and marks it done when filed. Nobody retells it, and
the denials are a list of their own.

- `action = push PREFIX`, on `posttool` and `denied` only (elsewhere the note is bad). PREFIX is one word, a kv prefix
  of 1 to 3 segments (`memo/pending`; `global/memo/pending` for one global list), so `PREFIX/<session8>/<seq>` fits the
  5-segment key; a trailing `/` is dropped; anything else (4 segments, an empty segment, a key the kv refuses) makes the
  note bad.
- A reading action, as `say`: the parameters its event takes (`tool`, `in`, `out`, `err` on posttool, `key`, `counter`,
  `count`, `window`, `before`, `when`) apply as they do to a say. It needs a session id (`[A-Za-z0-9-]{1,64}`): with
  none it passes and pushes nothing.
- Each push note that acts pushes ONE item to the queue `PREFIX/<session8>` (`<session8>` = the session id's first 8
  characters) in the hook's project (a `global/` PREFIX: the global list), through kvq's push: the store's one kv writer
  with `if_absent` on the new key, so there is no second writer; the push event goes to the events file as every push's.
  One implementation serves both events: what differs is only which fields the event fills.
- The item (its head, one line, at most 300 bytes, kvq's cap), whitespace runs made one space, ` | ` written ` / ` (kvq
  refuses it in an item), then cut to fit:
  - a failure (PostToolUseFailure): `<tool> failed at <HH:MM:SSZ>: <error head>`;
  - a call that did not fail (a posttool note with `err` no or any): `<tool> at <HH:MM:SSZ>: <result head>`;
  - a denial (PermissionDenied): `<tool> denied at <HH:MM:SSZ> [<rule>]: <reason head>`, and without a rule
    `<tool> denied at <HH:MM:SSZ>: <reason head>`.
- The rule of a denial: the reason's bracketed head, its text without the brackets (`[Irreversible Local Destruction]
  removes a tree` gives rule `Irreversible Local Destruction` and reason `removes a tree`). A reason that does not start
  with `[`, or whose `]` never comes, has no rule: the rule is empty and the whole reason is the reason.
- The body, one field a line, each field one line (its newlines made spaces):
  ```
  time: <RFC 3339 UTC, the hook's clock>
  tool: <tool name>
  error: <the first 300 bytes of the error text>      (a failure)
  result: <the first 300 bytes of the result text>    (a call that did not fail)
  rule: <the denial's rule>                           (a denial with a rule)
  reason: <the first 300 bytes of the reason, its rule cut off>   (a denial)
  input: <the first 120 bytes of the command (Bash), or of the tool's input JSON>
  session: <session id>
  tool_use_id: <id>                                   (absent when the event has none)
  ```
- What is cut, and why: the error, result or reason to 300 bytes and the input to 120 (enough to know what happened and
  to which call; the whole call is in the tool row and the transcript, found by `tool_use_id`); the rule to 100. Each
  field is redacted by shape first and cut after (`Field`: a secret is never stored half, past the redactor's reach), the
  cut marked `…[+N bytes]`. A call that names a dotenv file keeps only the file names as its input, and a denial of such
  a call keeps no reason (`[a dotenv file: content not recorded]`, as its row does): the reason may quote the command.
- The `HookOn` row: `push key=<hash> count=<n>`.
- PROMISE: when a push note acts and the hook returns, the item is committed under `PREFIX/<session8>`, or the reason it
  is not is in `hooks.log`; the call passes either way. One acting note, at most one item per event. A denial's item
  says when, which rule refused it, why, and what the call was, readable without the chat record.
- DEFERRED, on purpose: no dedupe (two failures of one cause are two items; the reader sights the second); not spooled (a
  lock held past the hook's wait loses that item, logged, as for counters); not idempotent (an event delivered twice
  pushes twice: kvq's push); the `HookOn` row and the push are two transactions; no `pretool`, `prompt` or `stop` push
  (no failure there); no cap on a queue's length (the reader archives a finished list); a reason whose shape changes
  (no bracketed rule) still pushes, with an empty rule.
- The notes (the starter set writes them off):
  ```
  hook/on/posttool/pendpush = off   /tool = Bash   /err = yes   /key = none   /action = push memo/pending
  hook/on/denied/denypush = off     /tool = .*                   /key = none   /action = push memo/denied
  ```
  A reader: `kv_queue claim prefix memo/pending/<session8> who reader`, files the item, then `kv_queue done` with its
  seq (`chatlog q claim memo/pending/<session8> reader` from a shell); `kv_queue ls prefix memo/denied/<session8>` lists
  a session's denials.
- Rollback: an older chatlog names a push note bad and keeps it off; the items already pushed stay plain notes.

### match command

Why: a guard that matches the raw command also refuses text that only names a word (`echo 'sleep later'`, a commit
message whose body says "the head of the list", a file written through a heredoc). A guard that fires on text teaches
agents to route around it.

- `match = command` on a tool event: `in` and `notin` read the command words of the call's Bash command
  (internal/shellwords, `Words`): words outside quotes as written; a wholly quoted word is text, except as a command
  name; mixed words joined as the shell joins them (`s'l'eep` is `sleep`); escapes and ANSI-C quotes decoded; comments
  and heredoc bodies are text; commands inside `$(...)`, backquotes, a shell's `-c`, `eval`, and a heredoc, here-string
  or pipe fed to a shell are read as commands, at most 4 levels deep. The contract, case by case:
  internal/shellwords/command_words.md.
- Only what `in` and `notin` read changes: the counter's key text, the hash, a rag's query and a deny's look back stay
  as they are, and the look back uses the same matcher.
- PROMISE: a word the shell would run is in the command words, written plainly or split by quotes and escapes; text that
  is only carried (quotes, comments, heredoc bodies) cannot fire the note. A note without `match` answers as before.
- DEFERRED: variables, aliases and functions are not expanded (`x=sleep; $x 5` passes); a program carried as text by
  another runner (`ssh host '...'`, `xargs`, `find -exec`, `watch`, `su -c`) is text.
- The guards above as command notes: add `/match = command` to `cut`, `sleep` and `helpcut`, and the `notin` for ssh is
  no longer needed for a quoted remote pipeline.

### lift never

- `lift = never` on a pretool deny: the deny refuses every call it matches, whatever the turn holds (no recall lifts
  it), for refusals that are never right on a host (a busy loop, a broad kill). The free check still wins: a call that
  only turns hook notes off, or is itself a recall, is never refused, so a note cannot lock the session out of undoing it.
- `count`, `window` and `when` still decide whether the note acts; `lift` only decides whether an acting deny can pass.
- `lift` on another event, on a note whose action is not deny, or on a rag note (`deny yes` included) is bad.

### actor

Why: a note meant for the person's own turn (for example an intent gate that refuses writes until a go word) must not
refuse a local subagent's calls. `actor = main` keeps it off them.

- `actor = any | main | sub`: `any`, or no `actor`, is as before, byte for byte. `main`: the note acts only on an event
  whose hook input carries no `agent_id`: the main thread's calls, and every prompt and stop event. `sub`: only on an
  event that carries one: a local subagent's PreToolUse, PostToolUse and PostToolUseFailure call (PostToolUseFailure
  checked live), and PermissionDenied and SubagentStop when Claude Code sends `agent_id` there (not checked here). Any
  other value is bad: the note stays off and its key is named at the next prompt, as for `match` or `lift`.
- A `substop` note with `actor = main` acts only if SubagentStop arrives without `agent_id`.
- A note skipped by `actor` is as a note that did not match: no counter move, no say, no deny, no `HookOn` row.
- A subagent still shares the session's counters: a note without `actor`, or with `sub`, counts its calls into the same
  per-session counter.
- Decided in the code: the pure T `ActorActs` (internal/hookon/domain, In{Actor, AgentID} -> Out{Acts}), checked in
  `domain.Match` beside the event check; `ParseActor` reads the word; the hook passes the hook input's `agent_id` as
  `MatchIn.AgentID` (internal/hook/hookon.go).
- PROMISE: a note with `actor = main` never acts on an event that carries an agent id, and acts exactly as before on one
  that does not.
- DEFERRED, on purpose: no `actor` value names a particular subagent type or id; a deny's look back over the turn
  (`lift`) is not filtered by `actor`.

### entry

Why: a note meant for the person's own interactive session (for example an intent gate that refuses writes until a go
word) must not refuse a `claude -p` fleet agent, whose first prompt has no go word. `actor` cannot tell the two apart
(both are a main thread); the entrypoint can.

- `entry = any | cli | sdk`: `any`, or no `entry`, is as before, byte for byte: the note acts in every session. `cli`: the
  note acts only when the entrypoint starts with `cli`. `sdk`: only when it starts with `sdk`. Any other value is bad: the
  note stays off and its key is named at the next prompt, as for `actor` or `lift`.
- The entrypoint is Claude Code's `CLAUDE_CODE_ENTRYPOINT`: `cli` in an interactive session, `sdk-cli` for `claude -p`,
  `sdk-*` for SDK runs. It is read on every event (prompt, pretool, posttool, denied, stop, substop): locally from the
  hook's environment, and on the server path from the `entrypoint` field the client already forwards in `POST /hook`.
- A note skipped by `entry` is as a note that did not match: no counter move, no say, no deny, no `HookOn` row.
- `entry` and `actor` combine: a note acts only when both act (for example `entry = cli` and `actor = main`).
- Decided in the code: the pure T `EntryActs` (internal/hookon/domain), checked in `domain.Match` beside the actor check;
  `ParseEntry` reads the word; the hook passes the entrypoint as `MatchIn.Entrypoint`.
- PROMISE: a note with `entry = cli` or `sdk` never acts on an entrypoint it cannot name: an empty or other one (an older
  hook client that does not forward it, a test) is unknown, and a gate never fires on what it cannot name. A note without
  `entry`, or with `any`, acts exactly as before.
- DEFERRED, on purpose: no per-value list beyond the two prefixes `cli` and `sdk`; a new entrypoint word (for example a
  future IDE one) counts as unknown until it is named. Claude Code's other entrypoints (an IDE or desktop session, for
  example) are unknown to `cli` and `sdk` today, so a `cli` note does not act there: check the session's real
  `CLAUDE_CODE_ENTRYPOINT` before relying on a `cli` gate. The prefix is not a word match: a word that merely starts with
  `cli` (for example `client`) counts as `cli`.

### max

Why: `count` says "N or more", never "N or less", so a reminder meant for the first mention of a word in a session
could not be written as notes. `max` is the upper bound.

- `max = N`, N a whole number from 1 to 1000000000, on a reading note (say, deny, rag, block, push), on any event. The
  note acts only when its count is N or less; the count is the one `count` reads
  (the window's, the count before the write with `before`, else the counter's whole total). With `count` too, both hold:
  `count` <= the count <= `max`. No `max` is as before, byte for byte.
- Without `count`, `max N` includes a count of 0: a note whose counter is 0 or absent acts. `count 1` with `max N` is the
  "first N times" form.
- Bad (the note stays off and its `/max` key is named at the next prompt, as for `count`): a word, 0 or a number over
  1000000000; a `max` below `count`; a `max` on `inc`, `dec` or `reset` (the count is read after the one write), or on
  `pop` (it reads a queue, not a counter, so a bound on its count would say nothing). A `max` on `attention` or `kind`
  is bad with the key `/action` instead (they read no counter).
- A note with `max` and no session id has no counter: it passes, as a counted note does.
- A note held back by `max` is as a note whose count is short: no say, no deny, no `HookOn` row.
- Example (made-up word WORD): said on the first prompt with WORD in a session only. The `inc` moves first in the
  event, so the say reads 1 on the first mention and 2 or more after it:
  `{"hook/on/prompt/firstinc": "on", "hook/on/prompt/firstinc/in": "\bWORD\b", "hook/on/prompt/firstinc/key": "none",
  "hook/on/prompt/firstinc/action": "inc", "hook/on/prompt/firstsay": "on", "hook/on/prompt/firstsay/in": "\bWORD\b",
  "hook/on/prompt/firstsay/key": "none", "hook/on/prompt/firstsay/counter": "firstinc", "hook/on/prompt/firstsay/count": "1",
  "hook/on/prompt/firstsay/max": "1", "hook/on/prompt/firstsay/action": "say load the WORD examples before the first step"}`.
- PROMISE: a note with `max` N never acts on an event whose count is over N, and acts exactly as before when `max` is
  absent.
- DEFERRED, on purpose: two parallel prompts of one session may both see count 1 (the same two-transaction limit
  `before` documents); an older binary marks a `/max` note bad (a parameter it does not know), so it stays off, and keeps
  the `inc` note running: nothing is said.

### First-use help (role `first_tools`)

Why: an agent uses a tool from what it remembers of tools with the same name. The tool's own help is one command away,
and a rule in text fades; so the hook shows the help itself at the first call that uses the tool in a session.

- The registry: the role `first_tools` (docs/system.md, a prefix, off by default) names a prefix; each note under it is
  one tool: value = its command name (one word, no `/`), body = up to 3 help lines, each the command name, exactly one
  help word (`instructions`, `--help`, `-h`, `help`) and at most 3 options (`mytool instructions --core`). Any other line
  is skipped and logged. No tool name is in the code.
- At PreToolUse, for a Bash call that is not refused: a tool is used when it is the command name of a simple command of
  the call (internal/shellwords, `Commands`; never an argument, never a lookup such as `command -v`). Its counter is per
  session and agent (a subagent gets the help too); while it is 0, the hook plans the tool's help lines, counts the
  tool, and the help's output is added to the call's context; a help call the agent runs itself counts without a run.
- Where it runs: on the caller's host, in the `chatlog hook` process, never in the server. The server (or the local
  handler when no server answers) only plans: it reads the registry, moves the counter and answers which argv to run
  (`first_runs` in the /hook answer). The hook client runs them with its own PATH and HOME, so the help is that of the
  binary the session will really run, on its own host: a server whose PATH lacks a tool, or a fleet agent whose hook
  forwards to another machine's server, still gets the right help.
- The run: through a port (internal/helprun), no shell, only argv in the help shape (one help word, then flags: the
  client checks every planned line again), the call's own command word as the program when it is an absolute or `~/`
  path (`~/` made the client's HOME), else the bare name through the client's PATH; an environment of PATH and HOME
  only; empty stdin; one shared deadline for all runs of a call, 4 s or 8 s after the hook started when that is sooner
  (Claude Code kills a hook after its hook timeout, 10 s); the process group killed at the end; the output cleaned of
  control bytes and terminal escapes and cut to the client's hooks field cap.
- Versions: an older `chatlog hook` ignores `first_runs` (no help shown, the counter already moved for that session);
  an older server sends none and its own answer still holds the help it ran itself.
- Who can write a registry note: anyone who can write notes, the session's own agent included; `chatlog kv lock` does
  not stop a set. So a note never names a program: it only picks help words for the program the call itself runs. What
  is left: the run happens before the call's own permission check, outside its sandbox, with the person's rights. The
  piece is off until the person sets the role `first_tools`.
- The contract: internal/hookon/firsttools_words.md.

### block at stop

Why: a rule over the answer a turn ends on (work that arrives from a tracker is intent: the answer must split it into
need, spec and how before anything is done with it) could only be a reminder: a say at `stop` reaches the session after
the answer is given, and nothing holds the turn. A `block` note refuses the turn's end once, so the session writes what
the rule asks for before it stops, and the rule is one kv note, not a Stop script of its own.

- `action = block TEXT`, on `stop` only (elsewhere the note is bad, stays off and is named at the next prompt as other
  bad notes are). When the note acts, the turn's end is refused once: Stop answers
  `{"decision":"block","reason":"chatlog hook/on/stop/<name>: TEXT"}`, the same shape and the same path the recall
  gate's block uses (docs/gates.md). TEXT may hold `{count}` and `{key}` as a say's does.
- A block note blocks once, never twice in a row, so Claude Code cannot loop on it: the stop that follows a block comes
  with `stop_hook_active` (a Stop hook already blocked this turn), and then no block note acts, whatever the answer
  says; when a Stop gate (the recall gate) already blocks this event, the gate's reason is the one given and no note
  blocks (the gate wins). The one exception is a `pop` note: after a block it blocks again unless its own block of
  this turn shows that nothing moved since (below, "pop PREFIX").
- The parameters at `stop` (stop only; at `substop` each of them is bad):
  - `tool`: a pattern over the whole tool name (the gates' tool form): the note acts only when the turn called a tool
    whose name matches. Where the turn is read from (`know.TurnFrom`, docs/gates.md): this session's own hook rows
    (the `tools` rows, docs above), every call recorded after the session's last Stop row that was not blocked. This hook
    wrote them before Stop runs and writes this stop's own row after the verdict (marked `[stop blocked]` when a hook
    blocked it, so the model's next stop still sees the whole turn), so a transcript that is missing, empty or behind
    can neither hide this turn's call nor lend an older turn's, a queued prompt in the middle of the turn does not cut
    it, and a prompt row never written does not lose it. The rows carry no agent, so a subagent's calls under the same
    session count too. The transcript's turn (main-thread calls since the person's last typed prompt) is used only when
    the session has no rows (hooks installed mid-session), the `tools` piece is off, the session id is empty (logged),
    or the read fails (logged); then a transcript behind the hook is believed (a tracker call of this turn can pass
    unblocked): keep the `tools` piece on. When neither can be read, a note with `tool` acts: a verdict, never a silent
    pass.
  - `answer`: a pattern, case-insensitive, per line (the gates' input form, as `in`), over the last answer of the turn:
    the note acts only when a line matches.
  - `notanswer`: the same form: the note acts only when NO line of the answer matches. An empty answer (a turn that
    ends on a tool call, or a text not yet in the transcript) matches no `answer` and no `notanswer`: a note with only
    `notanswer` acts on it.
  - The last answer: Claude Code's `last_assistant_message` field of the Stop input when it sends one; else the text
    blocks of the transcript's assistant entries after the turn's last tool call.
  - `in` and `notin` keep their meaning at `stop`: the turn's prompt (the transcript's when it is at this turn, since it
    passes over the entries the harness puts in the person's role; else the turn's last typed prompt row).
  - Warning: a block note with none of `tool`, `answer`, `notanswer` and `in` acts at every stop (once in a row, by the
    rule above). Give it at least one.
- `say` and `block` may both sit at `stop`; a say at `stop` is unchanged.
- Each block that acts is one `HookOn` row: `block key=<hash> count=<n>`.
- No `stop` note on: Stop answers byte for byte as before.
- PROMISE: a block note refuses a turn's end only when every condition it names holds (a matching tool in the turn, an
  answer line that `answer` matches, no answer line that `notanswer` matches, the prompt's `in` and `notin`), at most
  once in a row, and never over a Stop gate's own block; with no `stop` note on, Stop answers as before.
- DEFERRED, on purpose: `block`, `answer` and `notanswer` at `substop`; `in`/`notin` and the fallback answer still read
  the transcript when it holds a turn, which can lag (send `last_assistant_message`, as Claude Code does, and keep `in`
  off such notes); a stop whose own row was never written (a hook that timed out) leaves its calls in the next turn; a
  check that ALL of several lines exist in one note. The block-kind gate (answer blocks of kind `problem:` and
  `solution:` whose keys are checked in kv) is its own action: "kind (action), mode log|block" below.
- `notanswer` is per line: a note acts when NO line matches, so one note over `(need|spec|how)` passes as soon as ANY
  ONE of the three lines is there. A strict need + spec + how check is three notes, one per word. The patterns below
  also take the markdown an answer often wears: `need:`, `- need:`, `* need:`, `**need:**`, `**need**:`.
- The notes, an example (work that arrives from a tracker's MCP tools is intent; the answer must split it into need,
  spec and how). The loose form, one note (any one of the three lines passes):
  ```
  hook/on/stop/intentfilter = on   /tool = mcp__.*(jira|pmv1).*
                                   /notanswer = ^\s*([-*]\s+)?(\*\*)?(need|spec|how)(\*\*)?:
                                   /action = block intent_filter missing: write need:, spec: and how: lines (their how is a claim)
  ```
  The strict form, three notes, one per line the answer must hold:
  ```
  hook/on/stop/intentneed = on   /tool = mcp__.*(jira|pmv1).*   /notanswer = ^\s*([-*]\s+)?(\*\*)?need(\*\*)?:
                                 /action = block intent_filter missing: write a need: line
  hook/on/stop/intentspec = on   /tool = mcp__.*(jira|pmv1).*   /notanswer = ^\s*([-*]\s+)?(\*\*)?spec(\*\*)?:
                                 /action = block intent_filter missing: write a spec: line
  hook/on/stop/intenthow = on    /tool = mcp__.*(jira|pmv1).*   /notanswer = ^\s*([-*]\s+)?(\*\*)?how(\*\*)?:
                                 /action = block intent_filter missing: write a how: line (their how is a claim)
  ```
  A turn's end is refused at most once in a row by a block note, by one note (the first by name when several act): with
  two words missing, one note's TEXT is given, and the stop after it comes with `stop_hook_active`, so no note blocks
  again; the other word is named only at a later turn's end. (A `pop` note may block again, after an ack: below.)
- Rollback: an older chatlog names a note with `block`, `answer`, `notanswer` or `tool` at `stop` bad and keeps it off,
  and names it at the next prompt.

### pop PREFIX

Why: an agent's plan was kept in several places (a progress file, todo keys, open tasks, watchers that see a stalled
agent from outside), and the agent could end its turn with steps still left. `pop` makes the plan one kv queue
(docs/kv-queue.md) that the agent's own Stop reads: while an unacked step is left, the turn's end is refused with that
step and the ack that marks it done; when nothing is left, the turn ends as before.

- `action = pop PREFIX`, on `stop` only (elsewhere, `substop` included, the note is bad, stays off and is named at the
  next prompt). PREFIX is one word, a kv prefix that may hold `{agent}`; a trailing `/` is dropped. With `{agent}` read
  as one segment it has 1 to 3 segments, so the urgent list's items `PREFIX/now/<seq>` fit the 5-segment key; anything
  else (4 segments, no prefix, two prefixes) makes the note bad.
- The agent is named, never guessed: `CHATLOG_AGENT` in the session's environment, read by `chatlog hook` through its
  env port and forwarded to the server in the /hook request (`agent`, as `know_hook` is); the script that starts a fleet
  agent sets it. No name: the note passes. The directory is never read: a directory's name can belong to any session.
  `{agent}` in PREFIX is filled with the name, and it is the cursor name the lists are read with. A server older than
  the `agent` field refuses a forwarded request that sets it: update the server before the agents set the name.
- Two lists, each read once with kvq's List (the live items in seq order and the agent's cursor, one read, nothing
  moved), in the hook's project: the plan `PREFIX` and the urgent list `PREFIX/now`. The next step is the first urgent
  item above the agent's cursor on `PREFIX/now`; when there is none, the first plan item above its cursor on `PREFIX`.
- The note's other stop parameters (`tool`, `answer`, `notanswer`, `in`, `notin`) say when it is read, as for a block
  note. A pop keeps no counter and writes no `HookOn` row.
- A block answers `{"decision":"block","reason":"chatlog hook/on/stop/<name>: TEXT"}`, TEXT:
  - a plan step: `next <pos>/<N> of <prefix>: <item> (done: kv_queue op=ack prefix=<prefix> cursor=<agent> seq=<seq>)`,
    N the number of live plan items and pos the step's 1-based place among them;
  - an urgent step: `urgent first, <prefix>/now: <item> (done: kv_queue op=ack prefix=<prefix>/now cursor=<agent> seq=<seq>)`.
- The loop guard: the first stop of a turn blocks whenever a step is left. Each pop block writes one events row, event
  `HookOnPop`, tool `stop/<name>`, input the mark `<prefix> plan=<n> now=<m> top=<t>` (the plan prefix, the two cursors
  and the highest seq of the urgent list's live items at that block). A stop that a Stop hook already blocked
  (`stop_hook_active`) reads the latest mark of THIS turn: the session's rows after its last `UserPromptSubmit` row (all
  its rows when it has none; store.TurnInput: the mark is written before the turn's first Stop row, so the verdicts'
  Stop-row cut would lose it). It passes only when that mark names
  the same prefix and nothing moved: neither cursor is past the mark's and no urgent item above its top was pushed.
  Else it blocks: no mark this turn (another block won the first stop, or the mark is an earlier turn's), a mark of
  another prefix, an ack since, or new urgent work (urgent work never waits a turn). Every repeat block needs an ack or
  a new urgent push and both lists are finite, so the stop cannot loop. A stop after a block with no session id passes
  (no mark can be kept for it).
- What wins: a Stop gate's block (the recall gate) or a block note's reason is the one given; the pop then says nothing
  and writes no mark, and blocks at the stop after it (no mark of its own this turn).
- What passes silently: no `CHATLOG_AGENT`; a name the queue refuses as a cursor or a prefix (a space in the name, a
  prefix too deep once filled); nothing unacked on either list. A read that fails is logged, and the turn ends as it
  would without the note; a mark write that fails is logged and the stop passes (no block without its mark, so a
  failing store never loops a turn).
- The queue's shape: main (or the agent itself, from its plan) pushes one item per step, in order, with
  `kv_queue push prefix=task/<agent>`; urgent work goes to `kv_queue push prefix=task/<agent>/now` and is the next step
  whatever the plan says. The agent marks a step done with the ack the block names
  (`kv_queue op=ack prefix=task/<agent> cursor=<agent> seq=<seq>`, or `chatlog q ack` from a shell); k/N is the cursor
  against the list.
- The note:
  ```
  hook/on/stop/pop = on   /action = pop task/{agent}
  ```
- DEFERRED, on purpose: `substop` pops nothing; the claim and done states of an item are not read (the ack is the only
  done); with two pop notes on, only the first by name is read; the pop's line carries no seen count; the queue is read
  in the hook's project (the project of the `cwd`, or the one the client named), so whoever pushes the plan pushes it in
  that project.
- Rollback: an older chatlog names a pop note bad and keeps it off; the pushed items stay a plain queue.

### The seen count: (×N this session)

Why: the model sees how often this exact message already fired in this session, next to the message, without
counting itself.

- Every line the hook notes give the model (deny, block, say, a rag's lines with its `SOLVED:` lines and its miss text,
  a rag's deny) and every gate text (gate-act, gate-look-deny, gate-look-note, gate-recall, gate-wake, docs/gates.md)
  ends with ` (×N this session)` (the sign is U+00D7). The text before it is unchanged.
- N = 1 + the number of entries of this session's transcript that hold the message's marker. The transcript is the
  hook input's `transcript_path`, Claude Code's own JSONL journal: no kv counter, no extra file. One JSONL line is one
  entry, counted once even when the marker occurs twice in it.
- Only entries the harness delivered count: type `user` and `system` (a deny lands as a tool result, a block as a user
  text) and a hook's attachments (`hook_additional_context` and the other `hook_` types). The model's own words
  (`assistant` entries), `api-request` and `api-request-blob` copies and `hook_success` (it echoes the hook's stdout) do
  not, else one message would count two or three times. A tool result that quotes the message (a grep of the code that
  writes it) is a `user` entry and counts too.
- A marker is found as typed, as JSON writes it, and with `<`, `>` and `&` escaped as a Go writer's json.Marshal does.
- The marker of each message:
  - deny, block and a rag's deny: `chatlog <hooks-prefix>on/<event>/<name>:`, the head before the note's text;
  - say and miss: the first fixed part of the note's text (between its `{vars}`) whose head, cut after its first `: `,
    has 8 bytes or more; none: the filled line's own head, whose count then grows only while the vars' values stay the
    same (a note like `{count} fails` is such one);
  - a rag's keys line: `: ` and the keys (a key list that opens a longer one is counted in it too); a solution line:
    `SOLVED: <problem> -> <solution>`;
  - a gate: its text up to its first `: ` (e.g. `chatlog gate act:`); the look gate's note and refusal share the head
    `chatlog gate look:` (or `lookmcp`), so they count together.
- The transcript is read whole, once per hook event, and only when a note or a gate speaks: one reader serves the gates
  and the notes of the event.
- A missing or empty transcript gives N 1, and so does one the hook cannot read (logged): the message is never dropped.
  The transcript can lag the hook (the harness writes it after), so N is at worst one short; the store's hook rows are
  not read for this.
- A subagent's entries in the main transcript (`isSidechain`) count too: the count is the session's, not one agent's.
- `chatlog hook seen --transcript PATH --marker TEXT` prints N (the count + 1, one number) and exits 0; a transcript
  that is not there prints 1; one that cannot be read exits 1; a missing flag or an extra argument exits 2. It uses the
  same function, so a shell guard calls it instead of grepping the transcript.
- Not done: the four shell guards of llmtools (fleet-guard and the like) do not call it yet; a stop block's own entry
  kinds were not seen in a real transcript yet (no sample on the build host), so a block might count twice if the
  harness keeps it in two delivered entries.

### attention (action), mode log|block

Why: what a session keeps meeting (the person's repeated words, the calls refused, the calls that failed) should reach
the next prompt as two short lines the session copies, never as lines it computes or invents; and the answer that ends a
turn should carry them. The points and their weights are kv notes the person edits, read by the hook; nothing runs
outside chatlog.

- Points: `attention/p/<name> = "<cons> :: <regex>"` (global ones under `global/attention/p/`), the name `[a-z0-9-]`,
  cons 0..100, the regex matched case-insensitively; source weights `attention/src/<kind> = N` (0..100) for the kinds
  `his` (a prompt), `deny` (a refused call) and `error` (a failed call); `attention/00` is their index and is not read. A
  note that does not read is skipped and named at the prompt with the hook notes that do not read.
- `hook/on/prompt/<name>/action = attention` says two lines at each prompt:
  `attention: W name | ...` (the points with weight 60 or more, by weight, then name; at most 5; none: `attention: none
  from hook`) and `neglected: W name (T) | ...` (every scored point by weight x turns; at most 5; none: `neglected: none`).
- weight = min(100, the largest source weight of its hits + min(30, 3 x hits) + cons); hits are the session's events
  whose text the regex matches; a point with no hit is not listed. T = the current turn minus the last turn whose answer
  holds the point's name (the current turn when none did). A prompt sentence (split on `.`, `!`, `?`, new lines;
  lowercased; over 12 bytes) the person wrote more than once is a point `his: <its first 60 bytes>`, weight
  min(100, 40 + min(30, 3k) + 30), T the current turn.
- The events are the session's own hook rows (store.AttentionRows, one read of the newest 2000): each UserPromptSubmit
  row is a prompt and starts a turn; each Stop row holds the turn's answer; a tool call row is an error when its output
  begins `[failed] ` and a deny when it begins `[denied` (the classifier) or `[refused by ` (a hook). An output that only
  mentions a refusal is no event. The event that runs now is added to the rows read (its own row is written after the
  notes act). Rows carry no agent: a subagent's calls in the session count too.
- A prompt the harness wrote (a task notification, a subagent's hand-back frame, a message from another session or
  agent) is not the person's: a prompt whose text, new lines made spaces, matches the skip of `chatlog score` (the note
  `hook/score/skip`, else the role `score_skip`, see system.md) still starts its turn but is no `his` event, so it
  makes no `his:` point and hits no point regex. One list serves both. When the score patterns do not read (a bad
  marks or skip note), attention goes on with no prompt skipped and names the error at the prompt.
- `hook/on/stop/<name>/action = attention` checks the turn's last answer holds `attention:` and the name of every top
  point. `mode = log` (the default) lets the stop pass and writes the verdict as the note's HookOn row: action
  `attention` with count 0, or `attention-miss` with count = what was missing. `mode = block` refuses the stop once with
  `attention lines missing or wrong: <what>. Expected:` and the two lines, as `block` does (never when
  `stop_hook_active`, a gate's block wins, one note's reason when several act).
- An attention note takes no `count`, `max`, `window`, `before` or `when` (it reads no counter); `mode` is stop's only.
- What the rows hold for it: a failed call's output is stored as `[failed] <error>` (an interrupt is not marked); a Stop
  row's input is the turn's last answer (Claude Code's `last_assistant_message`, else the transcript's), capped and
  redacted as every stored field.
- Limits: a read that fails makes the note say nothing (the hook log says why; a stop passes, in block mode too); the
  2000-row window counts turns inside it; at stop the top is scored again with the turn's own events; a row the hook
  spooled counts at a later hook; failures stored before the `[failed]` mark count as nothing.
- Example (made-up), the notes as kv_write sets:
  `{"global/attention/p/cut-out": "30 :: \b(tail|head)\b", "global/attention/src/his": "40",
  "global/attention/src/deny": "25", "global/attention/src/error": "15", "hook/on/prompt/attention": "on",
  "hook/on/prompt/attention/action": "attention", "hook/on/stop/attention": "on", "hook/on/stop/attention/action":
  "attention", "hook/on/stop/attention/mode": "log"}`.
- Rollback: an older chatlog names a note with `attention` or `mode` bad, keeps it off, and names it at the next prompt;
  the attention notes themselves are plain kv notes it never reads.

### kind (action), mode log|block

Why: a session writes each block of its answer under a kind (`problem: <key> ...`, `solution: <key> ...`,
`neutral: ...`) so memory learns from it: a problem is looked up before it is answered, a solution is linked to its
problem and proven. The kinds are the session's words; the hook only reads them. A problem memory already solved should
be answered with those solutions, not solved again: the stop then carries them back to the session once.

- `hook/on/stop/<name>/action = kind` (stop only, no text) judges the turn's last answer with the pure T
  internal/stopkind (its steps: internal/stopkind/stopkind_words.md):
  - blocks: a line that starts with `problem:`, `solution:` or `neutral:` (any case; after one `- `, `* `, `+ `, `> `,
    `1. `, `1) ` or a `#`..`######` heading mark, and `**` bold marks) starts a block, which holds the lines up to the
    next such line; never inside a fenced code block (an unclosed fence, or a line that opens and closes a fence on
    itself, hides nothing); the lines before the first block are the lead, allowed when each starts with `attention:`,
    `neglected:` or `sit/`, else the lead is a block with no kind;
  - a block with no kind: `block N: no kind (problem:, solution: or neutral:)`;
  - `problem: K` whose key has solutions (solved_by or fixed_by edges, either direction, one hop; `global/` and `@label`
    cut from K): `block N problem: K has known solutions, answer with them:` and the top 3, each `  - <key>: <head>`,
    ranked proven first (the head holds a sha, rc=, exit, a count with its word, run N or #N), newest first, then by
    link count; at most 100 solutions of a key are read;
  - `problem: K` with none: the turn has a kv_read of K, or a kv_write that set or deleted K, else `block N problem: K
    was neither kv_read nor kv_written in this turn`;
  - `solution: K` (K the problem it solves): the turn has a kv_link solved_by (or fixed_by) FROM K, and the block, with
    its kind and key cut, holds a proof (a sha, rc=, exit, `N passed|failed|ok|green|red|tests|rows|cases|killed` or
    `N/M` with such a word, run N, #N), else a finding naming what is missing.
- `mode = log` (the default) lets the stop pass and writes the verdict as the note's HookOn row: `kind` with count 0, or
  `kind-miss` with count = the findings. `mode = block` refuses the stop with `answer blocks:` and the findings, as
  `block` does: never when `stop_hook_active` (the next stop passes, so solutions are shown once, and no store is read
  then), a gate's block wins, one note's reason when several act.
- The turn's calls are the transcript's turn (the deny path's reader; MCP tools whose names end in `_kv_read`,
  `_kv_write`, `_kv_link`). The note says nothing (the hook log says why) when the answer is empty, when the turn does
  not read, when the transcript lags the answer Claude Code sent (compared with whitespace collapsed), or when the
  problem keys' links cannot be read: never a block on a turn or a memory not read. Heads or link counts that cannot be
  read leave the solutions without them.
- A kind note takes no `count`, `max`, `window`, `before` or `when`; `mode` is taken by attention and kind only.
- Example (made-up), the notes as a kv_write set: `{"hook/on/stop/kinds": "on", "hook/on/stop/kinds/action": "kind",
  "hook/on/stop/kinds/mode": "log"}`; to block: `"hook/on/stop/kinds/mode": "block"`.
- DEFERRED, on purpose: a kv call through the chatlog CLI in Bash is not read as a call; a key inside a prefix read
  does not count as read; a used project's key (`K@label`) is compared without its label and its solutions are read in
  the hook's own project (global notes are found, a used project's are not); a bare `N/M` (`24/7`) is no proof.
- Rollback: an older chatlog names a note with action `kind` bad, keeps it off, and names it at the next prompt; set the
  note `off`, or `mode = log`, to stop it refusing stops.

### Rollback and limits of these pieces

- An older chatlog reads a note with `rag`, `similar`, `window`, `minscore`, `miss` or event `denied` as bad and off, and
  names it at the next prompt.
- An older chatlog reads a note with `match` or `lift` as bad and off, and names it at the next prompt: a deny written
  with either stops refusing after a downgrade. Remove both from the notes before running an older binary.
- A rag searches inside the hook: up to 1.5 s of meaning search per acting rag note (also at a denied event, whose output
  is owed); two rag notes with one query search twice. Its solutions cost one links read per project its keys live in
  and one or two head reads per project the solutions live in, on the same store, after the search.
- An older chatlog says a rag's keys without their solutions (`memory x{count}: ...`), the same notes and links.
- Counter rows are never removed (docs/kv-counter.md): a window reads its rows, a hot key's history makes the first-row
  lookup slower; "temp" is the window of the read, not a delete.
- An older chatlog adds no ` (×N this session)` and has no `chatlog hook seen`: a shell guard that calls it gets an
  error, not a number, and should print its message without the count.

Not now (later): a `recall` action (prepend what memory finds, as the prompt piece does), a key from a pattern's group,
a compaction of old counter rows.

## The notes near a written note: `hook/rel`

Why: when a note is written, the notes it repeats, replaces or contradicts must be found and linked in
the same turn (a new way invalidates the old one). It is not a hook event: it is part of the `kv_write` answer (the
server's `POST /kv/write`), so it reaches the model in the tool result, and a hook note can still act on it (below).

- On: `hook/rel` = `on` (project or `global/`, the project's own wins; off until written; another word is named in one
  `near` line and keeps it off). Nothing else to set: the embedder is the server's own (`--tei`).
- When: a committed write that changed a key under `rule/ known/ lesson/ fact/` (a `global/` key too), only keys in
  `set` (a counter's inc is no note), at most 3 keys a write by key order (the rest named in one line). Any other write
  reads nothing more and answers as before.
- What: each key's 3 nearest notes under the same shelves, best first, by meaning (one embed call for the write's keys,
  the kv vectors kv_search uses); by words, one search per shelf, scored as a rag's word hit (`store.WordShare`), when
  the embedder fails or a note's neighbours have no vector yet (the server embeds notes at its interval, so a burst of
  writes or a fresh store has none). Never the note itself (its key in its own scope); the same key in the other scope
  (a project `rule/x` beside `global/rule/x`) is another note and is named.
- The answer: `near`, one line a key, then how it was found when not by meaning, then the cap:
  ```
  rule/b near: global/rule/a known/c lesson/d - link what applies
  known/q near: none under rule/ known/ lesson/ fact/
  near: by words, embed: no note with a vector near rule/b (vectors come at the server's next interval)
  near: not looked up (at most 3 keys a write): rule/e rule/f
  ```
  Nothing is linked by it: the writer reads the notes and links what applies (supersedes, solved_by, problem_of,
  see_also), and tells the user of a contradiction.
- The bound: the note read and the nearest lookup share one deadline of 1 s from the commit; the embed call may take 3/4
  of what is left, so words still answer when the embedder does not. A failure is a line, never the write's error.
- A hook note on it: the answer is the PostToolUse text of `mcp__chatlog__kv_write`, e.g.
  `hook/on/posttool/nearsay = on`, `/tool = mcp__chatlog__kv_write`, `/out = near: [a-z]`, `/action = say read the
  near notes before you go on: link what the new note replaces`.
- Measured on the real binary (a temp data dir and its own server, the live embedder): off, the answer as before
  (14 ms the write); a burst with no vector yet, by words (35 ms); after the server's interval, by meaning (27 to 29 ms;
  a third note of one repeated lesson named both earlier ones); a `now/` key, nothing; `hook/rel = yes`, one line.
- Why no relation label: a small classifier for the relation was built and measured the same night and taken out
  (internal/rel/rel_words.md tells why).
- Known limits: the meaning search queries every vector per written key (as kv_search does); a client gone mid-write
  still costs the lookup (bounded); the hook/rel note is read on every watched write, also when off (one read).
- Rollback: an older chatlog ignores the note; a client of an older server never sees `near`.
