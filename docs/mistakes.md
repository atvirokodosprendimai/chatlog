# Mistakes

Up: index.md

One entry per mistake, newest first: what broke and who felt it, the cause, the rule, where the rule lives.

## 2026-12-13 A tool description grew past its character cap, seen only at the final run (task/noself)
- Who felt it: nobody; the final package run before hand-over went red on
  `TestEveryToolsTextAndTheInstructionsFitIn1500Characters`: kv_link's description with its parameters was 1613
  characters, over 1500, after one sentence about the new loop refusal was added (it was 1483 before).
- Cause: the description was edited as documentation, with gofmt and vet only; the cap lives in a test, and no test of
  internal/mcpserver ran while the text changed (the test budget runs packages once, at the end).
- Rule: before adding words to an MCP tool description, read its size line (`go test -run 'FitIn1500' -v
  ./internal/mcpserver` logs each tool's count) and keep the addition under the room left; a rule that does not fit goes
  to the docs and the refusal message. Where it lives: note only (the cap test catches it, late).

## 2026-12-13 A link plan named the global note without global/, and a sibling test kept the old subject (task/islwake)
- Who felt it: nobody; found before any plan was applied. `chatlog kv islands` wrote each edge's subject as the key read
  (`lesson/x`); applied from a project session, kv_link files such an edge under that project, where the wake filter
  and the channel (which read the global note's edges) never see it. The shared note on edge scope held this already.
- Then the fix's final run went red on `TestIslandLinksWords`: its wants were struct literals `S: c.note.Key`, which a
  grep for the JSON text of the old subject could not match.
- Cause: the plan's output was checked against its own fixture, not against how the store files the edge; the sibling
  search looked for one spelling of the changed value.
- Rule: a tool that proposes kv edges writes the subject as the store files it (global/<key> for a global note), and a
  changed value is searched for in every form the tests can hold it (JSON text, struct field, helper call) (note only).

## 2026-12-13 An insert landed after a table's closing brace, and a test run was chained on it (task/islwake)
- Who felt it: one wasted package run; the build refused it (`non-declaration statement`). An insert-after was numbered
  at the `}` of a slice literal instead of its last row, and the test ran in the same command as the write.
- Cause: the class of the shared mrw insert entries: the read showed the closer and the hunk named it.
- Rule: insert-after names the last row read; gofmt -l runs and gates before any test in the same command (note only).

## 2026-12-13 A scratch server began reading the real transcripts into a scratch store (task/islwake)
- Who felt it: nobody outside the host; the scratch store was deleted. A lab script ran `chatlog server --once` with a
  scratch `CHATLOG_DIR` but no `--source`, so the server took its default source, the user's own transcript folder, and
  began to ingest it; the lab's 60 s bound stopped it.
- Cause: the server's source and the data dir are separate settings; a scratch data dir does not make a scratch source.
- Rule: a lab server on a scratch store names an empty `--source DIR` and `--idle 0`, and stops with `server --stop`
  (note only; the lab script carries it).

## A replace that ended on a loop's closing brace added the function's brace again (task/notool)
- Who felt it: nobody; mrw's balance advisory (`{ +0 -> -1`) showed it and a read-back found the second `}` before any
  test ran. The replace covered a test loop up to its own `}` and the body ended with the function's `}` too.
- Cause: the body was written as the whole tail of the function while the range stopped one line short of that tail.
- Rule: a replace body ends on the same structure the range ends on; read past the range after a multi-line replace and
  act on mrw's balance advisory at once (note only; mrw prints the advisory).

## 2026-12-12 A README replace typed from memory broke two promise lines (task/ochook2)
- Who felt it: nobody outside; the README briefly carried a repeated half sentence (promise 2) and lost the words
  that said where the 1.x log goes (promise 5). Found when the whole README was read before the next edit.
- Cause: two replaces addressed a line by a regex and their bodies were retyped from what the line was thought to
  say, not built from the line as served; one body spanned two lines and left the old second line in place.
- Rule: a replace body is built from the lines served in this session (or moved with `from=`), and a multi-line
  change is a range replace with its anchor, never a one-line regex address. Note only.

## 2026-12-12 A scratch harness was swept into a commit (task/ochook2)
- Who felt it: nobody outside; an untracked scratch test (`test/disprove.scratch.ts`) landed in a commit and was
  amended out before anything was handed over.
- Cause: the scratch file was written inside the plugin folder (it imports the plugin by a relative path), and a
  later `git add packaging/opencode-plugin` added the whole folder.
- Rule: scratch files live outside the repo, or are listed in `.git/info/exclude` before any directory is added;
  commits add files by name. Note only.

## 2026-12-12 A detached server started with a trailing & held the shell 120 s (task/ochook2)
- Who felt it: the agent; one foreground call waited its whole bound and was moved to the background by the harness.
- Cause: `setsid ... &` in a foreground call keeps the call's pipes open; the known form is `setsid -f` (or the
  harness's background mode), which a later start used and which returned at once.
- Rule: start a server with `setsid -f` and its output to a file; never end a foreground command with `&`. Note only.

## 2026-12-12 The brief's plugin API was the 1.x one, and the host ran opencode 2.x (task/ochook)
- Who felt it: the agent; about 20 minutes went to a capture plugin that never loaded, until the opencode log said a
  plugin path must be a directory and then that 2.x wants `export default { id, setup }`.
- Cause: the research note was written against the laptop's 1.19.5 type package; the fleet binary was 2.1.4 and the
  type package beside it was still 1.19.4. `opencode --version` was read, but the plugin package version was taken
  as the API.
- Rule: before building on a plugin API, load the smallest plugin into the binary that will run it and read its log
  (note only).

## 2026-12-12 A command ran after the edit before it was refused (task/ochook)
- Who felt it: nobody; an opencode run chained after a refused mrw plan used the old scratch plugin, wasting one run.
- Cause: the plan and the run were joined with `;`.
- Rule: `rc=$?; [ $rc = 0 ] || exit` between an edit and anything that uses it (note only; the same rule as task/vjoin).

## A test row was inserted one line too far, inside the loop header (task/kpsight)
- Who felt it: nobody; go vet refused the file (`expected 1 expression`) before any test ran. A one-line insert-after was
  numbered at the `} {` line that closes a table literal instead of the last row above it.
- Cause: the insert was planned from a read whose last row and closing line were taken as one; the shared lessons hold
  the same class (an insert planned past what the read shows).
- Rule: an insert-after names the line read as the last row, read again with one line past it; vet or gofmt before any
  test (note only).

## A test ran after the edit it tested was refused (task/vjoin)
- Who felt it: nobody; one test run was spent on unchanged code. An edit plan was refused (an anchor named the wrong
  line), and the test chained after it in the same command ran anyway and passed, proving nothing.
- Cause: the edit and the test were joined with `;`, not gated on the edit's exit code.
- Rule: run a test only after the edit's exit code is read as 0 (`rc=$?; [ $rc = 0 ] || exit`) (note only; the same rule
  is in the shared lessons for chained commits).

## The join answered an empty success for a query of another length (task/vjoin)
- Who felt it: nobody; the join review and the adversary found it before the hand-over. Chunks of another length and a
  query of that length made the search pick chunks, and `NearChunks` returned no hits for any query that was not 1024
  floats: the search answered empty where the chromem index held every note.
- Cause: the conflict resolution turned the store's fixed length into "no hits" instead of a refusal, and the coverage
  rule counted chunks of the query's length without asking whether chunks can hold that length at all.
- Rule: a length chatlog never writes never reads chunks, and a vector read of the wrong length is refused, naming it;
  where it lives: `fromChunks` and `NearChunks`, with TestKVSearchOfAnotherLengthNeverAnswersEmptyFromChunks.

## 2026-12-11 A server's pid was taken from setsid's $!, and a live database was copied (task/vecsql)
- Who felt it: nobody; a scratch run. The stop tool answered "not mine (or gone)" for the saved pid while the server ran
  on, and a snapshot of its data dir was copied with it still writing; the copy was thrown away.
- Cause: `setsid CMD &` forks, so `$!` is setsid's pid, not the server's; the next step trusted the saved number.
- Rule: take a detached server's pid from the process list by its command line, and check the socket is gone before any
  copy of its files (note only; the same rule is in the shared lessons for setsid).

## 2026-12-11 Review fixes went in before their tests, so those tests never ran red (task/vecsql)
- Who felt it: nobody; the mutant at the end was killed by them. Nine fixes from the review panel were written, then
  tests for them, which first ran green.
- Cause: a batch of findings was handled fix-first to keep the parallel agents unblocked.
- Rule: a finding becomes a red test first, then its fix, even inside a batch (note only).

## 2026-12-11 A test checked more than its invariant and broke on a later, correct change (task/vecsql)
- Who felt it: nobody; one red run. The doctor --fix test hashed the whole data dir to prove the chromem dirs untouched;
  taking the server lock (a new file in the data dir) turned it red.
- Cause: the digest covered what the promise does not name.
- Rule: a test checks exactly what the promise names, here the two chromem dirs (note only).

## 2026-12-11 Two parallel agents in one package named test files and helpers alike (task/vecsql)
- Who felt it: nobody; caught at the join. Both added internal/store/chunks_test.go (add/add conflict), and two test
  helpers named legacyDir met in internal/vector.
- Cause: the briefs split files to write but not the names of new test files and helpers in a shared package.
- Rule: a brief for parallel work in one package names each agent's test file and helper prefix (note only).

## 2026-12-11 The first vec1 search lost notes on a chunks table filled in part (task/sqlnc)
- Who felt it: nobody; two adversary rounds found it before the hand-over. First any chunk of a kind switched every
  search to chunks (5 of 10 notes answered); then an equal count switched it while the sets differed (rows of no note,
  or of another model's vector length), losing a note or answering an empty success.
- Cause: the choice of the derived index was made by presence, then by count, never by the set it must cover.
- Rule: a search reads a derived index only when it covers every vector the store recorded, at the query's length
  (Store.ChunksCover); tests TestKVSearchTakesChromemWhileChunksIsPartial, TestKVSearchTakesChromemWhenChunksCountsMatchButTheSetDiffers,
  TestKVSearchTakesChromemWhenChunksHoldAnotherLength fence it.

## 2026-12-11 The release-binary rollback e2e never ran in CI (found in task/sqlnc)
- Who felt it: nobody known; every CI run since the test was added passed it as a skip.
- Cause: actions/checkout clones depth 1, the test builds an older release from history and skips without it.
- Rule: CI checks out the whole history (ci.yml fetch-depth: 0); a test that skips for a missing resource in CI is a gap
  (note only).

## 2026-12-11 The code pass missed four bugs the review found (task/scribeq)
- Who felt it: nobody; found before the hand-over. A dotenv call's output reached a push item with shape-only redaction,
  one replace pass left " | " in "a | | b", a deny rag refused the recall its own message asks for, and an intent deny
  rag was lifted by any recall in the turn.
- Cause: each new path copied part of a rule the old paths keep in one place (the dotenv swap in outputField, the
  free exemption written for `deny` alone, a look-back that builds its own match input).
- Rule: a new action that refuses or stores reuses the one helper of the old path, and a review with an adversary runs
  over every change to a gate (note only; tests TestPushItemHidesWhatADotenvCallPrinted,
  TestADenyRagNeverRefusesTheRecallItAsksFor fence these cases).

## 2026-12-11 A scratch check of a hook deny passed for the wrong reason (task/scribeq)
- Who felt it: nobody; three scratch runs showed no deny before the cause was read.
- Cause: a forwarded hook reads transcript_path only inside the server's configured sources; outside them the turn
  is blanked and a deny with no turn passes by design. hooks.log said so on the first run.
- Rule: read hooks.log after the first silent run, before any rerun; for a scratch check, stop the server so the event
  runs on the store (note only).

## 2026-12-11 The held check first saw only stored rows, not what the same write sets (task/kvlock)
- Who felt it: nobody; the adversary review built `set a/new` beside `del a` (a live child under a deleted parent) and a lock
  with `expires` that the sweep then removed, before landing.
- Cause: the words said "after the write", the code read the store before the write's own rows; and a lock note was treated as
  an ordinary note by expiry and sweep.
- Rule: a check that promises "after the write" reads the write's own sets and counts too; a test per same-write cell
  (internal/store/kvlock_test.go TestKVHeldAChildTheSameWriteSetsOrCountsIsLive, TestKVHeldALockTheSameWriteSetsHolds).

## 2026-12-11 mrw plans refused three times on line licences (task/kvlock)
- Who felt it: nobody; each plan was refused whole, nothing written wrong.
- Cause: a read sent to /dev/null licenses nothing; an anchor planned one line off after an earlier insert in the same file; a
  replace needs the line after its range served.
- Rule: read the range plus one line visibly before the plan, and read again after any write to that file (note only).
## 2026-12-11 Two answers for one directory's project key (task/projkey)
- Who felt it: the main chatlog session; its MCP kv reads with no project came back empty and the cockpit showed nothing of it.
- Cause: the repository's history was replaced (a new root commit). Callers holding the store read the root cache's old key;
  the MCP server and the forwarded hook asked git and got the new one. Two resolvers, one with the cache and one without.
- Rule: every caller in a directory names one key: the cached one, through project.Settle / api.Client.ProjectOf; held by the
  matrix test internal/mcpserver/projkey_matrix_test.go.

## 2026-12-11 A number in a decision question was not counted (task/projkey)
- Who felt it: nobody yet; a decision brief said about 2000 notes sat under the cached key, the count was 58.
- Cause: the number came from memory of a wake page, not from a command run in that turn.
- Rule: a number in a decision question comes from a command run in the same turn (note only).

## 2026-12-11 Changed message text and a Fake failure mode without grepping the tests (task/chsess)
- Who felt it: nobody; three tests went red at the final run, one more package run was needed (some test names ran four times).
- Cause: compact-now's queued line and the PreCompact stale-pane rule were changed from review findings; the tests that pin the old
  sentence and the old call list were not searched first.
- Rule: before changing a sentence or a fake's behaviour, grep *_test.go for it (note only; known lesson changed-text-sibling-test).

## 2026-12-11 A replace hunk dropped the line after the block it covered (task/chsess)
- Who felt it: nobody; go vet refused the build ("missing return") before any test ran.
- Cause: the replace of Fake.TypeLater's body ended on `})` and the new body did not carry the `return err` that followed.
- Rule: a replace ends on the line read as the block's last, read one line past it first (note only; lesson mrw-range-past-read).

## 2026-12-11 The scripts' tmux targets were copied without a run (task/chsess)
- Who felt it: nobody yet; caught by a probe on a scratch tmux server before landing.
- Cause: the replaced script typed into `-t =NAME` (tmux 3.6: "can't find pane") and allowed `.` in a session name (tmux renames
  it to `_`); both were ported as written.
- Rule: a ported call to an outside program is run once against the real program before it is called the same (note only).

## 2026-12-11 A replace hunk ended one line before the loop's closing brace (task/kvbody)
- Who felt it: nobody; gofmt refused the file ("expected declaration, found 'for'") before any run.
- Cause: the hunk's range stopped at the inner `}` and its body carried the loop's own `}`, so one brace was doubled.
- Rule: a replace of a block tail ends ON the line read as its closer (note only; known lesson mrw-replace-range-brace).

## 2026-12-11 One test name ran four times (task/kvbody)
- Who felt it: nobody; the test budget says at most three runs a name.
- Cause: a review fix added a global key to a table test and the want map named it `global/g` while a read names a global note by its
  stored key `g`: a red on the test, not the code, cost the extra run.
- Rule: a test that reads a global note back looks it up by the stored key (no global/ prefix) (note only).

## 2026-12-11 A sub-agent brief named /tmp instead of testenv.SockDir for sockets (task/hooksock)
- Who felt it: nobody outside; the whole-suite guard TestEverySocketPathOfTheTestsIsInASockDir went red twice (once on the
  code, once on a comment that named t.TempDir() on a socket line).
- Cause: the brief told the sub-agents `os.MkdirTemp("/tmp", ...)` from memory of the socket path limit, not the repo's
  helper; the guard reads the line, not the call.
- Rule: a brief for tests that open a socket names `testenv.SockDir`; the guard test holds it (a test refuses the step).

## 2026-12-11 A chained commit ran after a failed mrw write (task/hooksock)
- Who felt it: nobody; commit 535d124 lacked one comment fix, repaired in 8591fad.
- Cause: `mrw write ... ; git commit` with `;` and the write output not read.
- Rule: chain a commit to a write with `&&` and read the write's receipt first (note only; known lesson mrw-chained-commit).

## 2026-12-11 A sighting written as a project key beside the global one (task/ragsol)
- Who felt it: nobody; caught on read-back the same minute. A kv_write of `known/go-cache-vanished-host-2-2245` (found
  as a global note) landed in the project's scope, a second key of one problem.
- Cause: kv_search shows a global note's key bare with `project: global`; the write took the bare key.
- Rule: a sighting of a note found with `project: global` is written as `global/<key>` (note only).

## 2026-12-11 A replay's link was refused, its write not yet landed (task/ragsol)
- Who felt it: nobody; the first replay of the hook printed `memory open` for a key that should have been solved.
- Cause: two MCP tools/call lines sent back to back on one stdio are answered concurrently: kv_link ran before kv_write
  and was refused ("is not a key; write it first").
- Rule: a scripted MCP replay waits for a write's answer before a call that depends on it (note only: the replay script
  sleeps between them).

## 2026-12-11 Join bugs found only by the whole-suite run after the merges (task/tunnel)
- Who felt it: nobody outside; one extra fix round. Parts A2 and F were joined with only build and vet: F's []usesProject
  reached SQL args through A2's KVFind call (`unsupported type store.usesProject`), and A2's "uses only when asked" was
  undone by the client's KVRead calling the *WithUses form; a reviewer of the joined diff found the second.
- Cause: each part's tests ran on its own branch; after a merge that touched the same functions only `go vet` ran.
- Rule: after a merge that touches a function another part changed, run that function's package tests once before the
  next merge (note only: the parent agent's join step).

## 2026-12-11 A brief's fix contradicted a documented contract (task/tunnel part C)
- Who felt it: nobody; caught before code. The brief said a deleted project note must never hide the global one; the code,
  README, playbook and a test said deletion mutes on purpose.
- Cause: the bug note was written from the incident, not from the contract.
- Rule: before a fix, grep the docs and tests for the behaviour being removed; a contradiction goes to the owner (here the
  human agent, QUEUE-HUMAN) and the fix proceeds by prediction, named in the PR (note only).

## 2026-12-11 sed -i on a scratch script, a commit message word tripped the fleet guard (task/tunnel)
- Who felt it: nobody; a scratch file in /tmp and one refused command.
- Cause: habit (sed -i to switch a data dir in a test script); the fleet guard reads 'head' in any command text.
- Rule: scratch files through mrw too; reword a refused commit message (fleet-guard.sh holds the rule).

## 2026-12-11 Inserts by a counted line number landed one line off, three times (task/kvrel)
- Who felt it: nobody outside; three extra edits. An mrw insert-after with a number taken from an earlier read put a
  test function inside the previous one, an assertion outside its loop, and a replace left two stray lines; vet and
  gofmt caught each.
- Cause: the line numbers were counted from a read made before another write to the same file, or from a range read as
  one line shorter than it was (the same class as lesson/mrw-insert-past-read-0446).
- Rule: place an insert by the line just read whole (or an anchor), never by a number counted from an earlier read; after
  a balance advisory, read past the range before the next write.
- Where it lives: note only (here); mrw prints the advisory, it does not refuse.

## 2026-12-11 Tests that preloaded vectors hid that a fresh note has no neighbours (task/kvrel)
- Who felt it: nobody outside; found by the real-binary run, before review. Every api test gave all notes a vector at
  setup, so the nearest notes were always found; on a real server the notes of a burst have no vector until its next
  interval, the meaning search answered nothing and the word fallback never ran: an empty answer.
- Cause: the fake reproduced the steady state only; the real store's order (write now, embed later) was not modelled.
- Rule: a test of a lookup over derived data (vectors, an index) also runs with the derived data missing; a real-binary
  run is part of a lookup feature's proof.
- Where it lives: TestKVNearNoVectorYetFallsBackToWords (internal/search).

## 2026-12-11 A classifier was built before it was measured (task/kvrel)
- Who felt it: the task; about an hour of a port, a bound, notes and tests taken out again. The brief assumed a 0.6B
  model could label a relation; the first live probe (one prompt, 7 labels) gave one label for 4 of 4 pairs while two
  sub-agents were already building on it.
- Cause: the measure (a handful of real pairs with the wanted label) came after the build; the default path (`near`)
  that ships now needed no model at all.
- Rule: a model in a feature is measured on real pairs with the wanted answer before the code around it is built; ship
  the path that needs no model first.
- Where it lives: note only (here); docs/open.md keeps the evals.

## 2026-12-11 Two mutants did not compile and a fix ran before its red (task/kvrel)
- Who felt it: nobody outside; three runs that proved nothing. Mutants that left a variable unused failed the build (not
  a kill), and the KVNear scope fix was written before its two new tests had run red.
- Cause: the mutant was chosen by the line, not by whether the package still builds; the fix was applied in the same
  plan as the tests.
- Rule: a mutant is checked with `go vet` before its test run and only a test failure counts; a red test runs before the
  fix it proves.
- Where it lives: note only (here).

## 2026-12-10 A real-binary scenario proved nothing: its failures were three causes, not one (task/hookrag)
- Who felt it: nobody outside; one run lost (seconds). The window scenario failed `cat` on `none-a.txt`, `none-b.txt`,
  `none-c.txt`: the similar key keeps a file's base name, so these were three keys and no window could count to 2; the
  counter read ran from the repo's cwd and printed 0.
- Cause: the scenario was written from the intent ("the same failure") without asking what the key keeps.
- Rule: a scenario's repeats differ only in what the similar rule takes out (temp dirs, numbers, ids); a read of a
  project's counter runs from that project's cwd.
- Where it lives: note only (here); the fixed script is the run in hooks.md.

## 2026-12-10 Three sub-agents waited on reviewers whose answers came to the parent (task/hookrag)
- Who felt it: the task; about ten minutes of three idle sub-agents.
- Cause: a review agent a sub-agent starts reports to the top session, not to the sub-agent; the briefs said "start a
  reviewer and read it".
- Rule: a sub-agent never ends its turn waiting on its own reviewer; the parent relays the findings.
- Where it lives: note only (here, and said to the sub-agents of this task); the brief template is the place.

## 2026-12-10 A commit chained after go vet with `;` landed with vet red (task/hookcnt)
- Who felt it: nobody outside the branch; f7c169d had an unused import in internal/hook/hookon_test.go, so that package's
  tests did not build until 972627d.
- Cause: `go vet ...; echo vet=$?; ...; git commit ...` in one command: the commit ran whatever vet said; the same shape
  is in memory twice (lesson/mrw-chained-commit-sdltype58-0530, lesson/adr-verify-chained-commit-0225).
- Rule: a gate and the commit it guards are two commands; the commit runs only after the gate's rc is read as 0.
- Where it lives: note only (here, lesson/vet-chained-commit-hookcnt-1950); a hook that refuses a commit chained after a
  gate with `;` is owed (fleet-guard is the place).

## 2026-12-08 An mrw --sub on a regex over a whole index line replaced the line with the new size (task/chatpush65)
- Who felt it: nobody outside; docs/index.md line 9 (the open.md header) became `size=197` before the commit.
- Cause: `--grep '^- open\.md .*size=189' --sub 'size=197'` replaces what the pattern MATCHED (the line up to the size),
  not the size alone; the gotcha was in memory (known/mrw-sub-is-sed, five times) and was not read before the step.
- Rule: --sub only with a pattern that matches exactly the text to change; a line edit is a plan hunk.
- Where it lives: note only (here and the kv lessons on mrw --sub); the line was restored from git in the same turn.

## 2026-12-08 The act gate refused N parallel Agent calls after a recall: a task notification restarted the turn (task/gateturn)
- Who felt it: the owner; 13 parallel Agent calls were refused, then 6 more, about a minute lost while he waited.
- Cause: know.TurnOf took any non-meta user text entry as the person's prompt. A background task's `<task-notification>`
  has no `isMeta` (its `origin.kind` is `task-notification`), so each one began a new turn and the recall was behind it.
  internal/transcript already knew who the person is (origin kind + `machinePrefixes`); know kept a second, weaker copy.
- Rule: one answer to "did the person type this" (`transcript.Injected`), used by every reader: TurnOf, feedUser and
  the queued-command path; a new harness shape is one line in `machinePrefixes`.
- Where it lives: code (internal/transcript.Injected) and its test on real entries (internal/know/injected_test.go).

## 2026-12-07 mrw `--sub` on a plan's hunk header again: a function landed inside another (task/kpush)
- Who felt it: nobody outside the branch; knowpush.Followed was inserted in the middle of Line, the build said so, one
  `from=` move fixed it.
- Cause: I retargeted a plan's `@@ ... 112 insert-after` header with `mrw write --grep ... --sub ...` on the plan file in
  /tmp; mrw refused the path (outside its root), printed `incomplete`, and the next command in the chain applied the plan
  with the old line number anyway. The entry below this one says exactly this rule.
- Rule: a plan is written again whole (or its header fixed by a plan hunk) before it is applied, and the apply runs only
  after the edit's own exit code is 0 (`rc=$?`, never `;`).
- Where it lives: note only (this entry, the one below); kv lesson/mrw-sub-plan-header-kpush-0207.
- Again in the same task: `--grep 'ptr=open.md \| where .*size=184$' --sub 'size=186'` on docs/index.md replaced the whole
  matched span, so the header line lost its pointer and hint; restored from git by a plan hunk. A `--sub` is only safe when
  the grep matches exactly the text to replace (`--grep 'size=184'`), never a wider pattern that locates the line.
## 2026-12-07 mrw replace one line short left a stray `}` in similar.go (task/simdump)
- Who felt it: nobody outside the branch; gofmt/vet refused the file at once, one delete fixed it.
- Cause: a plan hunk `replace 180-182` carried four new lines ending in `}`, but the old `}` was line 183, outside the
  range: I planned from the line numbers of a read and counted the closing brace into the body, not into the range.
  The class of the 2026-12-06 range-past-read entries.
- Rule: a replace range ends on the old closing line when the new body carries one; read the range to its closing brace
  and match the line counts (old N, new N+added) before applying.
- Where it lives: note only (this entry); mrw's own `balance {` advisory flagged it on the write.

## 2026-12-07 mrw `--sub` on a plan's hunk headers left their anchors inside a Go body (task/wake2l)
- Who felt it: nobody outside the branch; list.go got three stray `Xanchor="..."` lines and lost the deletes they headed,
  the build said so, and the repair took four more writes.
- Cause: to make a refused plan say `delete`, I ran `mrw write --grep '^@@ ... replace ' --sub 'X'` on the plan file:
  `--sub` replaces only the matched text, not the line, so each header became body text of the hunk before it. The same
  class as the earlier `--sub` notes (it is a sed, not a line edit).
- Rule: a plan file is edited by a plan hunk over its own lines (or written again whole), never by `--sub`; read the plan's
  `@@` lines back before applying it.
- Where it lives: note only (this entry); the kv class known/mrw-sub-is-sed.

## 2026-12-07 the project's name in docs again: TestNoForbiddenWord red at the final run (task/wake2l)
- Who felt it: nobody outside the branch; the final `go test ./...` caught docs/wake.md:36 and two open.md lines.
- Cause: I wrote a LOADED example and the move steps with the owner's real project name; I did not recall
  lesson/chatlog-forbidden-word-1125 before writing docs.
- Rule: examples and steps in this repo name a neutral project (webshop); before a docs write, run the root package tests
  (`go test .`) as soon as the docs change, not only at the end.
- Where it lives: TestNoForbiddenWord (the check refuses it); this entry.

## 2026-12-06 a bool flag for the channel switch: CHATLOG_CHANNEL=off stopped `chatlog mcp` (task/chanemit)
- Who felt it: nobody (a review agent asked, the built binary showed it: exit 1, "parse error"); a user who wrote off
  would have lost every MCP tool, not only the channel.
- Cause: an urfave bool flag with an env source refuses any word strconv.ParseBool does not know, before the action runs.
- Rule: a switch read from the environment is a word with a pure parser (on/off and their spellings); an unknown word turns
  the feature off with a line on stderr and never stops the process that carries other tools.
- Where it lives: mcpserver.ChannelSwitch and TestChannelSwitchReadsOnAndOffWords.

## 2026-12-06 a probe set CHATLOG_PROJECT for `chatlog q push`, which takes --project (task/chanemit)
- Who felt it: nobody; my first end-to-end probe pushed all three items under the checkout's project, so only the global one
  came out and the run proved less than it said.
- Cause: I guessed the CLI's project input from the MCP server's (CHATLOG_PROJECT) instead of reading `chatlog q push --help`
  first; the CLI takes `--project`, else the current directory.
- Rule: before a probe uses a command's input, read that command's own help in the same turn.
- Where it lives: note only (this entry).

## 2026-12-06 the 1500-character cap test measured the checkout's directory name (task/linktypes)
- Who felt it: nobody outside; the final `go test ./...` in ~/fix/linktypes was red on kv_read (1501). The same base
  commit 3954f86 is green in a directory named `ltb` (1495) and red in one named `linktypes`: not this task's change.
- Cause: newServer read os.Getwd (and CHATLOG_PROJECT through project.Resolve) directly; the project default's name is
  part of every project parameter's text, so the test's answer hung on where it ran. An outside input with no port.
- Rule: a test that measures text the server builds passes the project in (newServerFor); a user's long project name
  still lengthens the real texts (kv_read sits at 1492 + the name's length): left for the owner, see open.md.
- Where it lives: TestEveryToolsTextAndTheInstructionsFitIn1500Characters builds the server for a fixed project.

## 2026-12-06 a longer MCP parameter text and a new test socket helper, both red only at the final run (task/kvlimit)
- Who felt it: nobody outside; the final `go test ./...` was red in mcpserver (kv_read's text 1590 characters, over the
  1500 cap) and testenv (four `serve("x.sock", ...)` lines whose path the guard cannot see built in testenv.SockDir).
- Cause: I changed an MCP description and added unix sockets to a test without reading the repo's guards on those two
  things first; both guards see every package, a package run of my own never does.
- Rule: before touching an MCP tool's text or opening a socket in a test, read descriptions_test.go (the 1500 cap) and
  testenv/sockdir_test.go (build each path with filepath.Join on a SockDir value in the same function).
- Where it lives: the two guard tests refuse it (they did here); this entry is the note to read them first.

## 2026-12-06 by ranked by its string, so a generator's src read above the owner's m (task/chatby)
- Who felt it: nobody (two review agents caught it before any run on a real store).
- Cause: rows of one (s, p, o) from several projects were ordered `stated_by DESC` to pick one; the plain string order
  is src > me > m, the opposite of the weight the field exists to carry.
- Rule: a value that carries a weight is ordered by an explicit rank of its meaning, never by its spelling.
- Where it lives: store byRank (m, src, me, unknown) and TestKVLinkAllProjectsReadsTheStrongestBy (every step of the rank).

## 2026-12-06 a written edge gained a field and three older tests kept the old shape (task/chatby)
- Who felt it: nobody outside; a review agent named two (similar_test, autolink's one-call test), the final run found the
  third (cmd/chatlog TestKVAutolinkUndoAndDanglingCommands) after this entry was written: the grep it asks for was not run.
- Cause: autolink and --similar began writing by, and only the new tests were changed; the tests that read the written
  edges back were not searched for, in the package and in the command's package above it.
- Rule: when what a writer stores changes, grep *_test.go of the whole repo for every caller of that writer (Autolink(,
  Similar(, "autolink") and change their read-backs in the same commit (the class of the 2026-12-05 changed-text entry).
- Where it lives: note only (repeats in this task: written, then broken again an hour later).

## 2026-12-06 an insert-before on a closing brace put a function inside another; a lookahead in a Go regexp (task/chatby)
- Who felt it: nobody; vet failed at once on the first, the second was seen on the read before any build.
- Cause: (1) the plan said `254 insert-before` where 254 was wording's `}`: insert-before a closer lands inside the
  block. (2) `,(?=https?://)` was written from habit: RE2 (Go's regexp) has no lookahead, so MustCompile panics at init.
- Rule: a new function goes after the closer (`insert-after` the `}` line, read in the same turn); a split that needs
  lookahead is a find-then-cut loop (splitURLList).
- Where it lives: note only; mrw's balance advisory named the first.

## 2026-12-06 a fixture URL held the word the words test forbids (task/chatby)
- Who felt it: nobody; seen when docs_test/words_test were read for the docs step, before any run.
- Cause: a test URL was copied from a real host name.
- Rule: fixtures use example hosts (x.dev, example.com), never a real host of ours.
- Where it lives: TestNoForbiddenWord (it would have failed the final run).

## 2026-12-06 a replace range ran past the lines read and dropped a call; an insert landed one line off (task/wakefollow)
- Who felt it: nobody outside the branch. (1) A test-graph replace (lines 20-30) was written from a read of 20-27: line 30,
  the delete of known/gone, went with it, so the deleted-key cell tested a live key; seen in the diff before the run,
  restored. (2) An insert-after 78 put a `case` one line below the switch's `}`: the build said so at once.
- Cause: both hunks were planned from line numbers, not from the lines on screen; mrw's balance advisory named both
  ("+1 -> +0", "closer line repeats"), and its pattern line said 3 of 10 writes carried one.
- Rule: a replace or insert is planned only over lines read in this turn, and the read covers one line past the range;
  after a write with a balance advisory, read the range back before the next step.
- Where it lives: note only (mrw advises, does not refuse); the class of the 2026-12-04 entry "a replace range ended
  before the function's closing brace".

## 2026-12-06 kvq: an open "[ ] item" head read as other; code was written before a red test (task/chatq)
- Who felt it: nobody outside the branch; the first kvq test run went red in kvq and api (every open item counted as other).
- Cause: parseHead found the marker by cutting at the first space, but the marker `[ ]` holds a space. All of kvq was written
  before one test had run, so the bug lived through eleven steps.
- Rule: a parser of a fixed marker matches the whole marker (HasPrefix), and the first test of a new package runs red before the
  second op is written.
- Where it lives: TestHeadsParseBack (every head form round-trips); fixed in 67a7f32. The order rule is note only.

## 2026-12-06 kvq review: a list read rows of the other scope; a cursor behind did not stop archive (task/chatq)
- Who felt it: nobody (caught by the review agents before merge).
- Cause: a project kv read also returns global rows, so `jobs` counted `global/jobs` seqs; archive checked items only, so a
  subscriber that had not read the last item lost it.
- Rule: a reader of a prefix filters by its own scope; archive needs every reader done, not only every item.
- Where it lives: TestAGlobalListAndAProjectListOfOneNameAreTwoLists, TestArchiveIsRefusedWhileACursorIsBehind (78f29f2).

## 2026-12-06 status lines to the owner in Russian (task/linkgen)
- Who felt it: the owner, reading the cockpit; main sent a note at 04:09 to rewrite PROGRESS in Lithuanian.
- Cause: a few short status lines between steps came out in Russian while the code and notes were English; no check
  looks at the language of a status line or a PROGRESS line.
- Rule: every line meant for the owner (status, PROGRESS, report) is Lithuanian; code, commits and kv values English.
- Where it lives: note only (the fleet brief says it; no check refuses it).

## 2026-12-06 a stray `cat > /dev/null;` held an audit command 120 s (task/linkgen)
- Who felt it: nobody outside the agent; the jq audit moved to the background and its first line said "Terminated cat".
- Cause: a leftover `cat > /dev/null;` at the start of a compound command with no stdin waits until killed: the class of
  known/stray-cat-stdin, already a hook warning (hook/check/rule/03) on the laptop, not on the fleet host.
- Rule: never a `cat` without a file argument in a compound command.
- Where it lives: note only here; the hook rule lives in the laptop's chatlog notes.

## 2026-12-06 the rule tests were written after the code, not red first (task/linkgen)
- Who felt it: nobody yet; the first run of TestFindRules was green, so no run showed that each case can fail.
- Cause: the rules were small and written in one go; the red step was skipped.
- Rule: a new rule gets its failing case before its code; where that was skipped, one mutant per selector shows the
  test sees it (done here on pick, see open.md).
- Where it lives: note only.

## 2026-12-05 a test compared a struct's printed form and went red when main added a field (task/wakerecent rebase)
- Who felt it: nobody outside the branch; TestReadRecentHas... failed after the rebase onto b984e9b.
- Cause: the test checked edges with fmt.Sprint(a.Out) == "[{ applies_to repo/x}]"; kvfollow added store.Edge.Inverse, so
  the printed form changed while the data stayed right.
- Rule: a test compares the fields it means, never the %v form of a struct another package owns.
- Where it lives: note only (fixed in 9efcfec).

## 2026-12-04 kv autolink took minutes for a list of aliases (task/kvsim, found by main on the laptop store)
- Who felt it: main; `chatlog kv autolink --dry` over 7 prefixes did not end in 120 s nor 600 s (context canceled), so
  the linking of ~3000 notes waited on it.
- Cause: autolink needed only every project's aliases and called store.Projects, which counts each project's exchanges and
  notes (two scans per project; exchanges has no index on pkey). On a generated store it was 11.05 s of 11.1 s; on a store of
  gigabytes, minutes. The run printed nothing while it waited.
- Rule: a reader takes the narrowest store read that answers it (AllAliases, one query); a bulk command prints progress.
- Where it lives: a check refuses it: internal/kvtool reads the store only through its `Notes` port (no Projects there),
  and TestAutolinkAndSimilarCallsStayBounded bounds the store calls on 3000 notes. `chatlog project ls` still counts (its output).

## 2026-12-04 a replace range ended before the function's closing brace, again (task/kvsim)
- Who felt it: nobody; vet failed at once ("expected declaration, found '}'"), fixed before a commit.
- Cause: a body that ends with `return ...` and `}` replaced lines up to `return` only, so the old `}` stayed: the class of
  the entry "two plan hunks off by one past their anchor" below, the same day; mrw's balance advisory said `+0 -> -1`.
- Rule: a replace body that closes a function covers the function's `}` line too; read past the range before writing it.
- Where it lives: note only (mrw's advisory names it on the write; not a refusal).

## 2026-12-04 a test socket under t.TempDir turned the macOS CI red on main (task/kvfollow, run 47420335247)
- Who felt it: main; chatlog CI macos-latest red on e089154 (TestClientSendsAWalkToKVReadWalk: bind: invalid argument).
- Cause: a new test listened on a unix socket under t.TempDir; on macOS that path (/var/folders/../T/<TestName>/NNN) passes
  the 104-byte sun_path. Two older tests in the same package made their own short dir; the new one did not, and Linux, where
  t.TempDir is short, cannot show it. The same class has hit the engine five times (TMPDIR length, kv known/*tmpdir*).
- Rule: a test's unix socket lives in testenv.SockDir(t) (short, cleaned up), never under t.TempDir.
- Where it lives: a check refuses it: internal/testenv TestEverySocketPathOfTheTestsIsInASockDir walks every _test.go
  (a socket path held only in a variable named elsewhere, never as a ".sock" string, passes it unseen).

## 2026-12-04 the same insert point a third time: a new function put between a doc comment and its func (task/kvfollow note 2)
- Who felt it: nobody; seen on the read after the write, moved back with a `from=` move before any commit.
- Cause: "insert before kvReadRequest" was written as insert-after the line before `func`, which is the comment's last line;
  vet and gofmt pass, since a comment above the wrong function is still valid Go. Third hit of the class of the entry below.
- Rule: to put a new function before another, insert after the blank line ABOVE that function's doc comment, and read the
  three lines around the point after the write. Third time = it belongs in a tool: a check that a `// Name ...` doc comment
  sits directly above `func Name` would refuse it (proposed, not built: go vet does not check it).
- Where it lives: note only. A fourth hit came writing this very entry: it went in after the previous entry's heading, the
  same "after the line above" slip in Markdown; seen on the read after the write and moved.

## 2026-12-04 two plan hunks off by one past their anchor (task/kvfollow)
- Who felt it: nobody; gofmt/vet failed at once and both were fixed before a commit.
- Cause: an insert-after line taken as "the line before the comment" landed inside a doc comment, and a replace range ended
  one line before the `func` line it meant to include, so the body's own `func` line made a duplicate. The anchor checks
  only line N, not the end of the range.
- Rule: read past the end of a range before writing it (mrw's balance advisory said so on every such write); vet in the
  same command after a write to Go.
- Where it lives: mrw's balance advisory and the pattern line (warns, does not refuse); note only.

## 2026-12-03 a plan hunk replaced one line too many and a test file stopped compiling (task/wakerecent)
- Who felt it: nobody outside the branch; one commit (fe14691) held a test file gofmt could not parse, fixed in the next.
- Cause: a replace range 94-97 written from the head of a function, not read to its end: line 97 was the `if` that opened
  a block, and its body stayed. mrw printed a `balance { +2 → +1` advisory on that hunk; it was not read before the commit.
- Rule: a balance advisory on a write is read before the next step; gofmt -l runs before every commit, not after it.
- Where it lives: note only (mrw's advisory says it; no hook runs gofmt before a commit on this repo).

## 2026-12-02 a go test run outside its own memory scope was killed with exit 137 (task/wakeheads)
- Who felt it: the agent only; the run had to be repeated (a lost test run of the budget), nothing was written.
- Cause: a `go test` started straight from the agent's shell, not under `systemd-run --user --scope -p MemoryMax=...`, so a
  kill (the cgroup cap or the pause that stopped the agent at the same time) took the run with it.
- Rule: every go test, bench or build of a fleet agent runs in its own scope, as the fleet brief says.
- Where it lives: the fleet brief (note only); no check refuses a bare go test.

## 2026-11-29 a plan line address guessed twice, off by one (task/chatjoin follow-up; the class of the mrw closing-brace entry)
- Who felt it: nobody; mrw refused the plan both times on its `anchor=`, nothing was written.
- Cause: a hunk range taken from the line count of an earlier insert, not from a read of the range.
- Rule: read the range, then write; every multi-line hunk carries `anchor=`, which is the gate that refused it.
- Where it lives: mrw's anchor check (refuses the step); a second hit of the class, the gate already in place.

## 2026-11-29 the side files refused an unknown key, so the next release would break a rollback to this one (task/chatjoin)
- Who felt it: nobody (found by rv-compat on the joined branch before any install).
- Cause: wake.json and hermes.json were made so that an older chatlog never reads a key it does not know, yet each was
  read with unknown keys refused: the same break, one release later. A strict reader was copied from config.json twice.
- Rule: a file a newer chatlog may extend is read leniently: an unknown key is a warning, never a refusal; only a file
  from before that every release reads (config.json) stays strict. One reader for every side file.
- Where it lives: internal/config readSide; TestAnUnknownKeyOfASideFileIsAWarning; doctor WARN in cmd/chatlog/install.go,
  TestDoctorWarnsOnAnUnknownKeyOfASideFile. B decided by main 2026-11-29.

## 2026-11-29 doctor said "config.json absent: defaults in force" over a broken side file (task/hermesingest, found in the join)
- Who felt it: nobody installed it; a broken hermes.json with no config.json passed doctor's config check.
- Cause: the check asked whether config.json exists before it looked at Load's error, written when Load read only it.
- Rule: a check returns the loader's error first, then describes the files.
- Where it lives: cmd/chatlog/install.go doctor "config" check; note only (no test of the doctor line).

## 2026-11-29 a test line used a helper declared below it (task/chatjoin)
- Who felt it: nobody; go vet failed the package build once.
- Cause: a check was added inside a test before the closure it called was declared, read from another part of the test.
- Rule: build and vet the package after a test edit, before its run.
- Where it lives: note only (go vet refuses it).

## 2026-11-29 new config went into config.json, which an older chatlog refuses
- Who felt it: nobody installed it; the owner's review of the branch: a rollback to the release binary would have stopped
  every CLI command on a config.json holding the new `wake` key or `"gate"` in `hooks.off`.
- Cause: config.json is read with unknown keys refused (rightly, for typos), so any new key or piece is a break for the
  binary before it; "off by default" was checked, "an older binary on the same files" was not.
- Rule: a new setting goes where an older chatlog never reads (wake.json beside config.json, notes in kv); `hooks.off`
  keeps only the pieces the last release knows; a new mechanism is turned off by its own note.
- Where it lives: scripts/compat-old.sh REV (runs every command and hook of the REV binary on what this one wrote, with a
  selftest that a refusal is seen); TestTheWakeSectionIsReadFromWakeJSON (no "gate" piece).

## 2026-11-29 a behaviour change was tested in its package only, and a test of the command went red
- Who felt it: nobody outside the branch; the final run of the touched packages caught it.
- Cause: kv autolink stopped making a pointer the subject of a supersedes edge; only internal/kvtool's tests were run
  after the change, while cmd/chatlog held a test of the old output.
- Rule: a change of what a command prints runs the tests of every package that names that command (grep the command's
  name in *_test.go), not only the package that changed.
- Where it lives: note only.

## 2026-11-29 an edit plan overwrote the --dump flag of chatlog wake
- Who felt it: nobody outside the branch; the build failed at once (a duplicated Commands line), the flag was restored.
- Cause: line addresses in a plan were taken from a read made before an earlier plan inserted an import, so every line
  below had moved by one; the hunk had no anchor, so nothing checked that the line was the one meant.
- Rule: every line hunk of an edit plan carries `anchor=` (the edit tool refuses a range whose first line does not hold it);
  read the range again after any write above it.
- Where it lives: note only (the edit tool's anchor check is the gate, used by habit).

## 2026-11-29 the first gates could lock a session out of its own tools
- Who felt it: nobody yet (found by the security review on the branch, before any install).
- Cause: a gate's patterns are notes, and a note an injected agent writes (`hook/gate/act/tool = .*`, an empty recall)
  refused every call, the `kv_write` that would turn the gate off among them.
- Rule: a write that can only loosen the gates (sets `hook/gate/<n>` to off, or deletes gate notes) is never refused.
- Where it lives: internal/gate (loosens, checked first in PreToolUse); TestTurningAGateOffIsNeverRefused.

## 2026-11-29 the dump's manifest was written outside the dump's lock
- Who felt it: nobody yet (rv-delivery on the branch): two dumps into one dir could leave one's manifest beside the
  other's pages, and a same-size change of a page passed.
- Cause: the manifest was a second write after Dump returned, and it held sizes only.
- Rule: the manifest is part of the dump: written under its lock, the old one removed first, each page's sha256 in it.
- Where it lives: internal/wake DumpWithManifest; TestDumpWithManifestReplacesTheOldManifestFirst, the sum case of
  TestDoneTakesAWholeNewDumpAndRefusesTheRest.

## 2026-11-29 mrw ranges that ended on a closing brace dropped or doubled it (branch task/hermesingest)
- Who felt it: nobody outside; two builds failed (internal/store/kvfind.go lost the `}` of KVFind, internal/hermes/build.go
  had one twice) and a test run was spent on a refused plan.
- Cause: a delete or replace range written from memory of the line numbers, not from a read of the range's last line.
- Rule: read the range's last line before a range write, and run `go build ./...` after every multi-hunk plan; mrw's
  "closer line repeats" hint is a stop, not noise.
- Where it lives: note only (mrw prints the hint; nothing refuses the step).

## 2026-11-29 code written before its red test (branch task/hermesingest)
- Who felt it: nobody; the Hermes reader, the ingest pass and kv_fts were written first and their tests went green at the
  first run, so no test was seen red before its code.
- Cause: the shape was planned whole and written whole before the tests.
- Rule: red test first, per step; a test seen only green is checked by its mutant at the end (done: one per member).
- Where it lives: ~/fix/common-process.md (red test first); note only here.

## 2026-11-29 a compiled .pyc was committed with the Hermes plugin
- Who felt it: nobody yet; the branch task/hermes-memory carried packaging/hermes-plugin/chatlog/__pycache__/ in one commit.
- Cause: the live test imports the plugin, Python writes __pycache__ beside it, and `git add -A` took it.
- Rule: generated files are ignored, never staged by hand.
- Where it lives: .gitignore (`__pycache__/`).

## 2026-11-25 FTS search took seconds: the filter join read the row of every match
- Who felt it: every session's recall; /search mode=fts answered in 1.4-10 s on a 58k-exchange file, past a 2 s
  first-turn budget, so recall did not land.
- Cause: store.FTS joined fts to exchanges and filtered before ORDER BY bm25 ... LIMIT, so a common word (24k matches)
  read 24k rows, 5-20k preads per query; on a filesystem that caches no file data each one is a disk read.
- Rule: rank in the full-text index alone, then filter only the top candidates in rank order, batch by batch.
- Where it lives: internal/store/fts_test.go (TestFTSReadsTheRowsOfTheTopMatchesNotOfEveryMatch counts read
  syscalls; TestFTSRanksAsTheJoinDoesWhenTheFilterDropsMostMatches keeps the join's order).

## 2026-11-25 main went red on TestNoForbiddenWord
- Who felt it: CI on main (test ubuntu + macOS) for commit 4a9fef5; the maintainer saw the failed job.
- Cause: docs/open.md named local paths of the maintainer's other project; this repo is standalone and words_test.go refuses
  that word anywhere. Before the push only TestDocs was run, not the whole suite.
- Rule: before any push to main run `go test ./...` whole (it takes ~15 s), never a single test; local paths of other
  projects never go into this repo's docs.
- Where it lives: words_test.go (the gate that caught it); the run-whole-suite step is a note only.
