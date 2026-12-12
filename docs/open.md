# Where work stopped

Up: index.md

State read 2026-11-25 (GitHub atvirokodosprendimai/chatlog and the maintainer's local checkout).

## Open on GitHub
- PR #4 `feat/hermes-memory-provider` (outside contributor): a Hermes memory provider in `packaging/hermes-plugin/chatlog/`,
  talking to the server over the local unix socket; closes issue #3. CI green (Analyze, test ubuntu + macOS).
  Review 2026-11-25 at ae4e8d4 (go test/vet/gofmt exit 0; plugin not loaded in Hermes): MERGE AFTER fixes.
  1. plugin clips by characters (head 400, body 8000: `__init__.py:51-52,358-362`), the server limits bytes (value 500,
     body 8192: `internal/store/kv.go:32,34`): long non-ASCII turns are refused, logged at debug only (`:364`).
  2. every turn's raw text goes to kv bodies unredacted (`/kv/write` is not redacted; transcripts and hooks are).
  3. `internal/know/window.go:17` maps whole model families to a 1M window without the `[1m]` suffix: a 200k user would
     get SLEEP at 600k (unsafe direction); needs a source or the suffix/override.
  4. the branch carries 9 commits of fix/embed-batch already rebased onto main (net diff 0): squash.
  5. Go changes not in the PR text: meter window detection (f9899df), redact regex escape depth (1c13b63).
  6. smaller: test_provider.py searches the contributor's own archive and writes kv in the live store; XDG_DATA_HOME
     ignored in python (`__init__.py:40`); prefetch error text says "not answering" for any error.
- Issue #3: ship a Hermes memory provider beside the MCP server (PR #4 answers it).
- Remote branch `fix/embed-batch`: not read yet.

## Branch task/notool (2026-12-13, not pushed; host-3, base 4a65dc48, hand-over 0c91e558, LANE fix PoC)
- The channel no longer pushes a global `tool/` note (channel.md "Knowledge lines"): `knowpush.Classify` skips the shelf
  `tool` after the counter and project checks, so neither a changed value nor a `solved_by` into it sends a line; the
  problem note a `solved_by` names is still sent. `KindTool` is gone. Supersedes task/chatpush65's `tool` kind.
- Proven: red table rows (tool/mrw, tool/fix with a solved_by in, tool/x with its own, an island tool note, tool/sightings)
  green after; one mutant killed; the real binary on a scratch data dir wrote tool/x, rule/y, known/z, linked known/z
  solved_by tool/x and changed tool/x: queue-events.jsonl held rule/y and known/z only.
- Next: main measures the PoC, then LANE ready (review panel, gates, land); install = server restart.

## Branch task/ochook2 (2026-12-12, not pushed; host-1, continues task/ochook a2f3b1c5, hand-over c0057474)
- An opencode plugin in `packaging/opencode-plugin/`: each opencode hook goes through `chatlog hook EVENT` (the same
  command Claude Code runs); the answer is placed back where opencode lets a plugin change things. No hook logic of its own.
- Two entries: opencode 2.x (`index.ts` -> `src/server.ts`, default `{id, setup}`, proven live on 2.1.4) and 1.x
  (`src/v1.ts`, tested only against the 1.19.4 type shapes). Tests: bun 89 pass (`BUN_BE_BUN=1 opencode test test/`).
- Live proof on host-1 (scratch store): SessionStart, UserPromptSubmit, PreToolUse rows (closed with output and
  duration) and HookOn say rows recorded; say notes and the wake digest reached the model. One spawn costs about 30 ms.
- Not working yet: a deny note or gate never fires in opencode, because chatlog judges a call only from a Claude
  transcript (hook/gate.go turnOf). Needs a decision: read the turn from the store's event rows, or have the plugin
  write a Claude-shaped turn file under the server's sources.
- `chatlog install --opencode` (not built): add `"plugin": ["file://<share>/opencode-plugin"]` to
  `~/.config/opencode/opencode.jsonc` (2.x; a `src/v1.ts` path for 1.x), copying the plugin to a share dir the binary
  knows, and `--uninstall` takes the line out. Left after it: opencode's own store (`~/.local/share/opencode/opencode.db`)
  read into the history, as internal/hermes reads Hermes's state.db.
- The PoC review's open findings are fixed on task/ochook2 (README Promise 1-6 says what holds now): one SessionStart
  promise per 2.x session; all per-session state in one bounded helper (`src/state.ts`: 1000 keys, 64 KiB held text per
  key); only one JSON object accepted from chatlog; logs through opencode 1.x's `client.app.log` or stderr on 2.x, a
  failure line once until chatlog answers again; runner exit + 100 ms drain, 1 MiB stdout cap, stderr reason on a
  non-zero exit; v1 `chat.message` parts carry ids (else the text is held); write back appends only. Left, named in the
  README Limits: a 2.x restart resends SessionStart; held context leaves 2.x only by the cap; the 1.x prompt path is not
  run live.

## Branch task/kvmq (not pushed; host-3; base main 147a8672, hand-over 5a365228)
- kv_search takes `queries`, other phrasings of the same question beside `query`: by meaning one embed call for all, one
  paged search per vector side by side (one vector source per request), joined by note at the best score, cut to limit
  after the join, own notes before used ones. `mode fts`: one KVFind per phrasing, same join (approximate: bm25 compares
  within one query only). Without `queries` the old paths run unchanged. Design, promise, limits: kv-cas.md section 6;
  code in words: internal/search/kvjoin_words.md.
- Measured before the code (30 notes, live store, limit 20): one query MRR .70 found 27/30; three phrasings by max MRR .80
  found 29/30 (three client calls, 3.3 s). Not measured yet: one server call with 3 phrasings on the live store.
- Proven: search (with -race), api, mcpserver packages green at 5a365228; one mutant (first-seen hit wins) killed by
  TestJoinKVHits and TestKVSearchManyJoinsThePhrasings; MCP tool text under the 1500 cap (kv_search 992 characters).
- Untested: the MCP handler reading `queries` (no test reaches the MCP argument; it uses the existing stringList reader).
- Next: main fetches task/kvmq from host-3, opens the PR, installs, measures one call with 3 phrasings against 3 calls.

## Branch task/vjoin (not pushed; host-2; task/vecsql 9a1d00b3 + task/sqlnc fdbf0a03, hand-over 7414f17a)
- One branch for one PR: vectors in SQLite (task/vecsql) joined with the ncruces driver and the vec1 search (task/sqlnc).
  Every vector lives in `chunks(id, parent_id, kind exchange|kv, vec)`, exactly 1024 float32 (bge-m3); the server writes
  it in the transaction that marks its row embedded; `chatlog doctor --fix` copies the old chromem dirs once (meta row
  `vectors_sqlite/<kind>`). Design: vectors.md (store, migration) and storage.md (driver, search).
- One schema, one writer: `chunksSchema` in internal/store/migrate.go is the only DDL of chunks (added the additive way,
  in migrate's transaction); `putChunks` in internal/store/chunks.go is the only function that writes chunk rows
  (`MarkEmbedded`, `KVMarkEmbedded`, and `CopyChunks` for doctor --fix and tests). sqlnc's `PutChunks` and its encoder are
  gone.
- Search: one decision per search (`fromChunks`, `Store.ChunksCover`): chunks through vec1 when they cover every recorded
  vector, else the chromem index in memory, the fallback before doctor --fix. A query that is not 1024 floats never reads
  chunks: chromem answers, or with no index open the search is refused naming the length.
- Measured end to end on a copy of a data dir the ee35ac05 server made (20960 kv vectors, chromem only): kv_search median
  of 10 queries 747 ms on the old server; doctor --fix copied 20960, missing 0; the new server loaded 20960 from chunks in
  354 ms; kv_search median 379 ms; top 5 equal for 10 of 10 queries. task/sqlnc measured 209 ms on its own copy of that
  store: the gap is not explained yet.
- Open for the maintainer: (1) the server still builds the chromem index in memory at every start, also after
  doctor --fix, when vec1 answers every search (about 4 KiB per vector of RAM and the load time): keep it (the pick made
  for now) or build none for a kind recorded as copied (ingest then needs a path without an index); (2) the live store's
  run: stop the server, `chatlog doctor --fix`, start it; (3) an older binary run after the fix writes vectors only to
  its chromem dir: they are not served until doctor --fix runs again (a WARN at start says how many).
- Next: PR from task/vjoin; the profile of the 379 ms; doctor --fix on the live store with the maintainer's yes.

## Branch task/scribeq (2026-12-11, not pushed; host-3, base 54319ce, hand-over 8fd74a4)
- Hook note action `push PREFIX` on posttool and denied (hooks.md, "push PREFIX"): one kv queue item at
  `PREFIX/<session8>` per matching event through kvq (the store's one writer): time, tool, error or `[rule]` + reason
  head (300 B), input head (120 B, the command for Bash), redacted; a dotenv call keeps no result, error or reason.
- Pretool `rag` queries the Bash description then the command; `deny = yes` refuses with the found keys and heads when
  the top key passes minscore, lifted by a recall after the last same call; `intent` matches the description
  (hooks.md, "rag at pretool, deny, intent"). A deny rag never refuses a recall or a loosening write.
- `notin` (same form as `in`): a match skips the note (no move, no say, no deny), in the one matcher (hooks.md, "notin").
- Starter set (BOOTSTRAP section 7), all off: pendpush, denypush, toolrag, helpcut, cut (notin ssh), sleep.
- Evidence: `go test ./...` rc 0 at 8fd74a4; one mutant (Act's push select) killed by 3 tests; real binary on a
  scratch data dir: failures and denials queue one item each, successes none, a local tail refused, an ssh one passes.
- Not run: the note-off case and toolrag on the binary (unit tests only); the toolrag `in` pattern was not compiled on
  a store (a bad one turns the note off, named).
- Next: a person turns pendpush on and writes the scribe that claims memo/pending; review, then merge.

## Branch task/kvlock (2026-12-11, not pushed; host-2, base 0c98a77c, hand-over de449a38)
- kv deletes keep the tree (docs/kv-lock.md): a del of a key with live children after the write is refused (children the same
  write deletes do not count, ones it sets or counts do); a note `lock/<p>` = `append` refuses every del under `<p>` (a global
  note covers every project, `<p>` starting `global/` locks global notes, a project's own covers its keys); a lock note takes no
  expires and only `chatlog kv lock|unlock` changes one (MCP kv_write refuses); sweep skips held keys and counts them.
- Code: one check in internal/store/kvlock.go (checkDels inside kvWrite's tx, KVDelHeld for callers that ask first), the pure
  key speller internal/kvlock, cmd/chatlog/kvlock.go, mcpserver lockRefusal, kvtool sweep (retry once on a held write).
- Proof: red tests per cell (store, kvlock, sweep, CLI, MCP), mutant on the same-write exclusion killed, review flow (Sonnet,
  4 Haiku, rv-adversary two rounds: round 1 two breaks fixed with red tests, round 2 none), go test ./... at de449a38: 31 ok.
- The owner picked the whole-tree delete in one write; the stricter leaves-first reading was not taken.
- Next: land; then `chatlog kv lock global/rule` (or what the owner names) on the live store.

## Branch task/kvbody (2026-12-11, not pushed; host-1, base 842a04f, hand-over 9feb101)
- kv_write: a set without a `body` entry keeps the key's body; `body {key: ""}` drops it and warns; inc/dec keep it; one note named twice in
  set is refused (docs/kv-cas.md section 3). One helper `liveBody` in internal/store/kv.go used by kvWrite and kvIncTx.
- Proof: red tests internal/store/kvbody_test.go (head-only set lost the body + warned; body "" refused), green after; mutant
  `body = liveBody -> ""` killed by 3 tests; real binary over MCP on a scratch CHATLOG_DIR (/tmp/kvb/run.sh: kept, dropped with warning,
  no-body key stays none, queue body kept through claim, two spellings refused, inc keeps body); go test ./... once (mcpserver text cap
  fixed after), touched packages store, mcpserver, kvq, api ok.
- Next: PR, then install; the three agents' lesson global/lesson/kv-set-drops-body-harvest-1252 can then be marked solved.

## Branch task/hooksock (2026-12-11, not pushed; host-3, base 34c0989, hand-over 159003d)
- `chatlog hook` forwards the whole input to the server over the socket (`POST /hook`, one handler `hook.Run`, the
  server's store), project resolved on the client, fail-open to the local path (docs/hooks.md "Forwarded to the server").
- Proof: red tests `cmd/chatlog/hooksock_test.go`, `internal/api/hookclient_test.go`, `hookserve_test.go`,
  `servehook_test.go`, `internal/ingest/covers_test.go`; mutant `forward := false` killed; real-binary run in
  `/tmp/hsr` on host-3; suite 32 packages ok, vet 0.
- Waits on the owner: keep EOF-after-send as a local fallback (rare double) or drop it (rare loss); now kept.
- Known, not fixed: `runServer` returns before Shutdown ends (store closed early), drain truncates before writing and
  drops a bad spool line silently.
- Next: install the branch on the server and the fleet hosts, then FLEET_CHATLOG_HOOKS=1.

## Branch task/ragsol (2026-12-11, not pushed; host-2, base/main-34c0989, hand-over cca8fb3)
- A rag says the solutions its problem notes already name: `SOLVED: <problem> -> <solution>: <head>` first, then
  `memory xN open: <keys>`; links read one hop with KVEdges, fixed_by read as solved_by (internal/hook/ragsolved_words.md).
- Proof: red test hookon_ragsolved_test.go, pure Act test TestARagSaysSolvedThenOpen, one mutant (links dropped: red),
  the real binary on a scratch store (installed binary: `memory: k1 k2`; this branch: the SOLVED line, then open).
- Waits main: rebase onto a main with the hooksock work (none reachable on host-2). Deferred: the act gate's recall says
  keys only; no test of a used project's problem or an o_project solution (see the words file, Deferred).

## Branch task/tunnel (2026-12-11, not pushed; host-2, base/main-d451193 + task/kvrel d83fdc9, hand-over a4f9e65)
- Parts: A `uses` note (read-only reach of named projects: kv_read, kv_search, the rag), B `o_project` on kv_link, C a
  deleted project note no longer hides the global one (contract change, waits the owner), D hook-note `before`/`when`
  (solution reminder notes in the PR body), E act gate autorecall, F readable project paths, G channel knowledge debounce,
  H link kinds `uses`/`docs`, I near on a large store (words beside meaning from the start). Words file per part.
- Waits the owner: C's contract; D's `when = pending` gate (silent once the problem is recorded); E default on; F's
  workspace = the reading project's root's parent (no config); G default 30 s.
- Deferred: an index of live ids for near (~170 ms per read at 5000 notes); KVFind's GROUP BY growth; the root cache is
  never pruned; subfolders not checked on disk nor used as a filter; hook counters read after the write in a second
  transaction.


## Branch task/kvrel (2026-12-11, not pushed; on base/main-d451193, hand-over 3164808, review fixes 03d7a26)
- kv_write answers `near` (hooks.md, "The notes near a written note"): each changed rule/ known/ lesson/ fact/ key's 3
  nearest notes, `- link what applies`, when `hook/rel = on`; search.KVNear (meaning, words per shelf when the embedder
  fails or the neighbours have no vector yet; self only in its own scope); one 1 s bound; package internal/rel (pure).
  store.WordShare is now the one word-hit measure (hookon.WordScore calls it).
- Built, measured and taken out the same night: a classifier for the relation itself (an OpenAI-compatible endpoint named
  by notes, labels same / supersedes / contradicts / solves / problem_of / see_also / unrelated, a hard 1 s bound and
  `near` as the default past it). Two evals on a 0.6B model (qwen3-0.6b) showed it useless: one prompt with the 7 labels
  gave one label for every pair (`solves` 123 of 123 in main's eval, `same` 8 of 8 here, with the list reversed or as
  letters too); one yes/no question per relation answered no to every question for 9 of 9 real pairs, a true replacement
  among them (main's second eval agreed). The owner then asked for no classifier in the hooks. To try again: a larger
  model, and an eval set of note pairs with the wanted label per relation before any label is shown.
- Needs a server restart after install; `hook/rel = on` in one project first.
- Next: main lands the branch, installs, turns `hook/rel` on, and reads a week of `near` lines for false neighbours.

### What a classifier could trigger later (not built; ranked by value, from the events chatlog records)
Each would need a model that passes its own eval set first (see above).
1. The kind of a failure (PostToolUseFailure `error`): flaky / env (disk, net, ssh) / code / denied -> a hook note picks
   its rag shelf or names the flaky-test node; today `testfail` is a regex over the command, blind to every failure
   that is not a test run. Failures are the most frequent event that costs a turn.
2. Agent pushes (`agent/<name>` in queue-events.jsonl): needs the main session / information only -> wake the main
   session only for the first; today every stale or serial notice wakes it.
3. A short reply's intent (UserPromptSubmit of 1-3 words): go / heard / correction / stop, read by the gates instead of a
   regex.
4. A turn's answer at Stop that claims done without evidence (a status word, no sha, count or exit line) -> a Check miss.
5. The relation of a written note to its `near` notes (this branch's first aim) -> a suggested link.
6. A global note's change (knowpush): knowledge worth pushing to every session, or noise.
7. A kv value over 200 bytes: a payload inlined where a pointer belongs -> say where to put it.

## Branch task/hookrag (2026-12-10, not pushed; on base/main-8068a78, hand-over 616d582)
- Hook notes (hooks.md): action `rag [PREFIX ...]` (top 3 keys at or over minscore 0.70 by one 0..1 score, words always,
  meaning when the embedder answers), `key=similar` (errors of one cause, one counter), `miss` (said when nothing
  passes), `window DUR` (a count of the last DUR from the counter's own rows; no schema change); Claude Code's
  PermissionDenied wired (row `[denied: reason]`, event word `denied`, its say owed to the next hook).
- Built as three parts side by side (rag, window, denied) and joined: one count, `CountIn`, for Act and the search.
- Needs `chatlog install` again on every host (the new event); the notes stay off until written.
- Decision for the owner: the miss is said when only the word search answered (embedder down).
- Found, not fixed: the store stamps kv rows with the wall clock (no clock port), so a hook test of the window leans on
  the machine's date (internal/hook/hookwindow_test.go); kv.go drops a row time that does not read in three display
  reads (:607, :638, :754).
- Next: main lands the branch, installs (server restart + `chatlog install`), writes the failsim/failrag notes in one
  project, and checks the miss and the keys on a real repeated failure with the embedder up.

## Branch task/hookcnt (2026-12-10, not pushed; on base/main-f88971b, hand-over 972627d)
- Counters on any kv key (kv-counter.md): kv_write/`/kv/write` inc and dec in the write's transaction, kv_read `sums`,
  CLI `chatlog kv inc|dec|get`; store `KVPlan.Inc`, `KVSum`, `CheckKey`.
- Hook notes `hook/on/<event>/<name>` (hooks.md "Hook notes"): say, deny, inc, dec, reset, count; the fail rule as four
  example notes; package internal/hookon (pure) + internal/hook/hookon.go. PostToolUseFailure wired (failed calls' rows
  were never closed); needs `chatlog install` again on every host.
- Later: `rag` and `recall` actions (prepend what memory finds, as the prompt piece), a `block`
  action at `stop`, a key from a pattern's group, a counter's TTL, a compaction of old counter rows.
- Known limits listed in hooks.md and kv-counter.md (not spooled, double delivery counts twice, subagent shares the
  session's counter, transient sum overflow, the unmeasured extra read).
- Next: main lands the branch, installs (server restart + `chatlog install` for PostToolUseFailure), then turns the
  fail rule's notes on in one project first (rule/fail-counter-gate-2113: anchor first, deny after a week).
## Branch task/chatpush65 (2026-12-08, not pushed; on base/main-bff0713)
- Knowledge lines also carry a GLOBAL `tool/*` note whose value changes (kind `tool`), to every session: a tool's how-to
- Superseded by task/notool (2026-12-13): `tool/` notes are no longer knowledge lines at all; see that branch above.
  changed on every host (mrw v1.97) and no session heard it. One case in `knowpush.Classify`; channel.md says it.
- A `tool/` note a `solved_by` points at is kind `tool` now (was `solution`); it is still re-sent at that link.
- Not done here: install (CI, laptop + fleet binary, server restart) is main's; sessions see it after the server restarts.

## Branch task/chanemit (2026-12-06, not pushed; on base/main-3f9e878)
- `chatlog mcp` is a Claude Code channel (channel.md): declares claude/channel, follows queue-events.jsonl by inotify, sends
  this project's and global/ pushes under agent/ and global/core/ as notifications/claude/channel. `--channel`, CHATLOG_CHANNEL.
- The push event names the resolved project key and carries the item; `GET /project` (Client.Project) resolves a name.
- Not done here: no install; the live check in an interactive session is the owner's step (restart with the dev channel flag).
- Not Linux: the channel is off (no inotify); a kqueue watcher would be its own task.


## Branch task/linktypes (2026-12-06, not pushed; on base/main-3954f86)
- kv_link kinds `problem_of` (inverse has_problem: a problem -> its situation) and `solved_by` (inverse solves: a problem
  -> its solution); `fixed_by` stays, read as the same relation (store.KVRelation), inverse still `fixes`, no edge rewritten.
- One list `store.KVPredicateTable` {name, inverse, meaning}: KVPredicates and KVInverse derived; the MCP enum and kv_link
  text (with each meaning and the few-and-exact advice), `chatlog kv link --help` and the seed take it; instructions,
  skill.md, playbook.md, kv-walk.md are hand text checked by two tests. Solution first: follow 1 out-edges and the walk's
  level order. Design: kv-walk.md (Problem and solution).
- Compat: follow 1 out-edge ORDER changes for a key with fixed_by beside affects/blocked_by/decided_by (same edges, same bytes
  each). The repo has no CHANGELOG; this section is the change note. Not done here: no install, no live MCP call (clients see
  the new kv_link text and enum after a server restart and /mcp); the kv legend (sit LINKS line, hook/check/rule/06) lives in
  the live store, not the repo: main updates it.
- Found, not fixed (owner): kv_read's MCP text is 1492 characters + the project name's length (each project parameter
  names the default project), so a project name over 8 characters puts it over the 1500 cap a client is shown; the cap
  test now builds the server for a fixed project (mistakes.md 2026-12-06), so it no longer depends on the checkout.
## Branch task/chatq (2026-12-06, not pushed; on base/main-9500d9a)
- `kv_queue` (MCP, one tool, op field), `POST /kv/queue`, `chatlog q <op>`: a kv prefix as an append-only log; queue/task list
  (claim atomic by if_value, retried on store.ErrCondition) and pub/sub (cursor keys `<prefix>/cursor-<name>`). Design: kv-queue.md.
- Every push writes one line to `<data-dir>/queue-events.jsonl` (kvq.FileNotifier); delivery to sessions (socket) is not built.
- todo/ task/ on/ waits/ not migrated; brief.sh and fleet-tick unchanged (agent progress as `agent/<name>` shown only in a test).
- Not done here: no install, no live MCP call against the running server.


## Branch task/wake2l (2026-12-07, not pushed; on base/main-ca742e5)
- The wake list has two layers: global/wake/* (the thinking every project shares) first, then the project's own wake/*
  keys (its specifics); a project value `off` skips the global entry of its name for that project. Dump and outline:
  `== GLOBAL` / `== PROJECT <name>`; LOADED `global: ... | project <name>: ...`; `chatlog wake done` takes it and the
  one-layer line. `chatlog wake load --layer project FILE` (or a `layer project` line, `off KIND/N` lines). Design: wake.md.
- Not done here: no install. Moving one project's specifics out of the global list is main's step after the install, from
  that project's checkout (so it resolves to its own key): `chatlog wake load --layer project --dry-run project-wake.txt` (a file with
  `layer project` and the specific file/prefix/step lines), then without `--dry-run`; then `chatlog wake load --dry-run
  global-wake.txt` (the global list without them), then without; then `chatlog wake --dump DIR` there and in a second
  project, and read both `== PROJECT` sections and LOADED lines.

## Branch task/wakefollow (2026-12-06, not pushed; on base/main-9500d9a)
- Wake list line `follow PREFIX DEPTH` (global/wake/follow/<n>) and `chatlog wake --follow N` (0 off): the dump and the
  outline show what kv_link relates to the keys under PREFIX, DEPTH hops both ways, heads only, through store.KVWalk with its
  new Objects option (pointers shown, never walked). LOADED gains `follow=K` only while a line is on. Design: wake.md, kv-walk.md.
- Not done here: no install; the laptop's list gets `follow now/ 2` and `follow waits/ 2` from main after the merge, and the
  dump's growth is measured then.

## Branch task/chatby (2026-12-06, not pushed; on base/main-48f29b1)
- kv_link `by` (m|me|src) per edge: MCP item field, HTTP `{s,p,o,by}`, CLI `chatlog kv link [--by] [--del] S P O`
  (through the server socket); column kv_link.stated_by (additive); read back on follow 1, the walk's via and the export.
  An add without by keeps the live edge's by; under "*" the strongest by is read; `/kv/link` answers `stated`, so a client
  sees an older server that dropped it. Design: kv-link-by.md.
- `chatlog kv autolink` is the source-edge generator: every edge it writes says by=src; new rules R7 file lines and R8
  URLs; `--similar` writes by=me; `--dry` shows 20 edges.
- `--dry --from` the live store's export of 2026-12-06 02:59 (host-2:~/fix/linkgen-scratch/kv-after.json, 5505 keys):
  default prefixes 3937 keys, 505 new source edges (file 487, url 18; the R1-R6 edges were already written), 381 pairs
  already linked; every prefix: 799 (file 652, url 23, named 89, repeats 22, chat 12, family 1). File extensions met:
  go sh yml md ts jq sql rs js json tsx py mjs, no false file.
- Not done here: no install, no live run. The edges written before keep by unknown (a run skips linked pairs); marking the
  2026-12-06 source edges by=src from their undo file is main's step if wanted.

## Branch task/linkgen (2026-12-06, not pushed; on base/main-9500d9a)
- `chatlog kv autolink` rules R1-R6 (named, wording supersedes with a negation guard, repeats classes in text order,
  chat:<id> -> decided_by, alias@sha, families by stem and write time), one edge per pair, already linked pairs skipped,
  one transaction; `--undo-file F` (written ahead, refused when F exists) and `--undo F`; `--dangling` prints a plan,
  `--apply PLAN` writes a filtered plan; `--from FILE` runs --dry / --dangling on a kv_read export. Design: kv-linkgen.md.
- Over the live export (5460 keys, 2026-12-06 02:00Z): 83 new source edges with the default prefixes (149 with all);
  dangling 1001 (repoint 33 global/X, delete 968; 541 of them to deleted now/ keys). Nothing applied by this branch:
  main runs `--apply PLAN` on the laptop after reading the plan.
- One mutant on pick (`case linked[p]` off) killed by TestFindRules and the second-run test.
- Written to the live store over the socket (2026-12-06 02:10-03:05Z, the agent, not this branch's code): 5375 meaning
  edges (tf-idf candidates -> a Haiku per shard proposes -> a second Haiku verifies, ~95% kept) + 55 source edges of
  the rules above, 14+1 transactions; 8 model `supersedes` read as partial were turned to see_also. One undo file of
  5438 lines in the --undo form: host-2:~/fix/linkgen-scratch/written/all-undo.ndjson (`chatlog kv autolink --undo F`).
- rule/ fact/ lesson/ known/ task/ tool/ notes under 5 links: 2395 -> 869; with none: 502 -> 6. Dangling is printed
  only (1005: repoint 34 global/X, delete 971, of them ~540 to deleted now/ keys): main applies a filtered plan.

## Branch task/kvlimit (2026-12-06, not pushed; on base/main-af8e145)
- `kv_read limit` without `context` is a cap, never a refusal: follow 0/1 answers `{keys, truncated?, total}` (first N in key
  order), follow 2+ cuts `reached` in walk order and adds `total`; `rerank` alone stays refused. Design: kv-walk.md.
- The ranked answer is pinned to the one recorded on af8e145 (kvgolden_test.go). Client `KVReadPage`; old servers say restart.
- Open for the owner (class sweep): `context` with follow 0/1 is still refused; no offset after a cut (`limit` returns the
  same first N; to page, narrow the prefix). Not done here: no install, no live MCP call (needs a server restart + /mcp).

## Branch task/kvfollow (2026-12-04, not pushed)
- `kv_read follow` is a depth 0..10 (5 recommended): 2 or more adds `reached`, the keys met walking the links both ways, each
  once at its shortest depth with head, depth and via edge; capped at 500 (`truncated`). Design: kv-walk.md.
- follow 1 output unchanged (TestKVReadFollow1IsUnchanged); the MCP server refuses a non-whole follow (was truncated).
- in-edges name their inverse (superseded_by...): follow 1 only with `inverse`, a walk always (main's note 1, 2026-12-04).
- `context` ranks the reached keys (embed, fts fallback, optional `rerank` of the best 50, `limit` 20, `ranked_by`), main's note 2.
- superseded keys marked `superseded_by` on a walk and ranked below the current ones (note 3); test sockets in testenv.SockDir with a guard (the macOS CI red on e089154).
- Not done here: no install, no live MCP call against the running server (clients see the new text after a reconnect).

## Branch task/simdump (2026-12-07, not pushed; on base/main-8440194)
- `chatlog kv autolink --similar --dry`: lists the pairs at `--min-score` highest first (30, all with `--all`);
  `--clusters` groups them into connected components. Next: main merges, installs, lists clusters on the live store for
  the note dedup. Design: kv-autolink.md.

## Branch task/kvsim (2026-12-04, not pushed; on base/main-57c4058)
- `chatlog kv autolink --similar`: under-linked notes linked to their nearest by the stored head vectors, no model call;
  `--dry` prints the score histogram and 30 pairs to pick `--min-score` from (a write needs it). Design and numbers:
  kv-autolink.md.
- autolink no longer calls store.Projects (per-project scans of the exchanges, >600 s on the laptop store): AllAliases,
  72 ms on a 5300-key generated store; progress to stderr every 3 s.
- kv_read rank: freshness (score x 1/(1 + age_days/30), rule/ fact/ tool/ /180), before the superseded partition (kv-walk.md).
- Not done here: no run against the laptop store; main runs `--dry` there, picks the score, then writes.

## Branch task/absorb (2026-11-29, not pushed)
Moves session mechanics that lived beside chatlog as scripts into chatlog; everything new is off until a note or the
config turns it on. `chatlog install` writes the same settings.json as before (the gates live inside the hook events it
already wires); `chatlog doctor` gains three checks (gates on a synthetic call, gates in force, the wake section).
- gates (docs/gates.md): wake, act, look, lookmcp, recall; `hook/gate/<name> = on`.
- wake: `wake.json` beside `config.json`: `{"wake": {chat_bytes, max_bytes, recent_minutes, commands}}`, the manifest, `chatlog wake done "LOADED ..."` (docs/wake.md); the dump's `=== KV recent` part, on by default (20 min), recent=K in LOADED (task/wakerecent).
- digest: `hook/digest/<kind>/<n>` adds a prefix; with `hook/score/marks` a clear digest shows session scores.
- `sit/<g>/recall = <object>`: a word-fired situation prints the notes linked to the object, values and all.
- commands: `chatlog kv autolink|sweep`, `chatlog score SESSION`, `chatlog day [DATE]`.
- rollback: `scripts/compat-old.sh 5c70a56` runs the release binary on what this one wrote: compat ok (2026-11-29).
## Local, not on main
- `task/kv-expires` (+5 commits on main 36dc2a1): kv_search by meaning, kv_link edges and kv_read follow/linked_to/age,
  `instructions --core`, optional `expires` per key with `kv_read stale=1`, stale prefixes task/ todo/ promise/.
  Also `task/kv-cas`, `task/kv-cas-main` (if_absent / if_value). Not pushed. Which of them the installed binary was built
  from is not checked: the installed binary has no version verb.
- `design.md` untracked in the checkout (system design write-up of 2026-11-13).

## Install (how it was done)
Build `go build -o bin/chatlog ./cmd/chatlog`, copy over the installed binary, restart the chatlog service;
MCP clients pick up new tool fields only after a reconnect (`/mcp`).

## Branch task/hermesingest (2026-11-29, not pushed)
- chatlog reads Hermes Agent's state.db read-only as exchanges (internal/hermes, internal/ingest/hermes.go), opt-in by
  hermes.json (beside config.json, so an older chatlog keeps working) or `chatlog install --hermes`; kv notes by words (kv_fts, `kv_search mode fts`), GET /info;
  the Hermes provider writes turn notes only while the server does not read its state.db (turn_notes auto|on|off).
- Rollback (main 2026-11-29): the Hermes homes are in hermes.json, never config.json; cmd/chatlog/rollback_test.go builds
  the release 5c70a56 and runs every command and the server on what this install wrote.
- Not checked here: a live Hermes and its real state.db (the schema was given, no data), the real Hermes provider load,
  what parent_session_id means in Hermes (every session is read as main), a session that ends with no later message
  (its last exchange keeps closed=0 until a row comes).

## Branch task/chatjoin (2026-11-29, not pushed)
task/absorb with task/hermesingest merged in (a merge commit, both histories). Conflicts were config, README index,
open.md and mistakes.md, each kept both ways. wake.json and hermes.json are read by one reader (internal/config
readSide), where an unknown key is a warning (stderr; `chatlog doctor` prints WARN and exits non-zero), never a refusal,
so a newer chatlog may add one (decided by main 2026-11-29). Both rollback checks run on the joined tree and each covers
the other branch's side file: scripts/compat-old.sh 5c70a56 (now installs with --hermes) and
TestReleaseBinaryAcceptsWhatThisInstallWrote (now writes wake.json).

## Known, not fixed (found by review on task/chatjoin, 2026-11-29; older than the join)
- `install --hermes` and hermes.json, internal/install/install.go: the write checks for a change (`:240`) and renames
  (`:247`) with no lock between, and `hermes()` (`:104`) is outside the three-try loop (`:108`), so two installs at once
  can drop one home while both say changed; no fsync before the rename (`:247`), so a power loss may leave an empty
  file; hermes.json is written (`:160`) before runOnce (`:109`) reads settings.json, so a broken settings.json leaves the
  home added and the install exits with an error.
- A broken side file, internal/config/config.go: `Load` returns `File{}` on a wake.json or hermes.json error
  (`:255`, `:260`), dropping a good config.json; `hook` goes on with that zero config (cmd/chatlog/main.go:169-182), so
  `since`, `timezone`, `sources` and `hooks.off` silently fall back to their defaults.
- config.json trailing text, internal/config/config.go:242: one `Decode`, so text after the first JSON value is
  ignored (the side files refuse it); kept, since a stricter parse could refuse a file users have now.

## Next
1. Finish the PR #4 review; merge or ask for fixes; thank the contributor in the PR.
2. Decide the local kv branches: push them as a PR onto main, so main = what runs.
3. Give the binary a `version` verb (the installed build cannot be named today).
4. docs/wake.md and docs/kv-cas.md quote a person verbatim and dated (public repo): rewrite as plain intent.
5. task/absorb: merge, install the binary, turn on per machine what the scripts did (the gates' on notes, the wake
   section, `hook/score/marks`, `hook/digest/clear/<n>`, the `sit/<g>/recall` notes), then drop those hook lines.
6. task/chatjoin (task/absorb + task/hermesingest joined): test on the laptop against the live Hermes and chatlog; then merge.
7. task/kpush (knowledge push: kv write/link -> knowledge line -> channel and prompt hook, docs/channel.md, docs/hooks.md):
   main verifies in a live session (two sessions, a global rule written in one, the other's channel or prompt shows it), then merges.
