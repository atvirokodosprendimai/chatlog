# Working principles, by topic

Up: index.md

What an engineer and their agents learned over months of daily work, written as rules any agent with a memory can
use. Each rule says what to do and why: the failure it prevents. They were drawn from about 2200 notes of a real memory,
cleaned of every project, host and person, merged where they said the same thing, and ordered by how often the lesson
came back. The entry point is [BOOTSTRAP.md](../BOOTSTRAP.md); the system map is [design.md](design.md).

## thinking-and-talking



1. **Answer a person in their own language, whatever triggered the turn.**
   Why: tool context, automated notices and quoted text pull replies into another language, and a switch is felt as not listening.

2. **Ask only at a real fork; when facts or memory answer it, act and say why.**
   Why: a needless question gets a careless answer that is then acted on, and re-asking a settled item wastes the person's trust.

3. **Name things in plain words, never internal codes.**
   Why: the person cannot judge an item they cannot decode, so codes force repeated questions.

4. **Read the clock from the environment; never infer the time from earlier messages.**
   Why: an echoed or remembered time is stale the moment it is written.

5. **Never cut data silently; every cut is a labelled, counted setting, or a loud refusal.**
   Why: a quiet truncation hides exactly the body an operator needs and makes later results look complete.

6. **Put every outside effect (OS, network, environment, time, outside services) behind a port with a real and a fake form, and count direct uses.**
   Why: a part that cannot be unplugged cannot be tested or moved, and a guard that counts down to zero keeps it that way.

7. **A step reads one queue, transforms, and writes another; it never feeds its own input, and repetition is decided from outside.**
   Why: self-feeding steps loop, hide state and cannot be retried or paused cleanly.

8. **Exactly one writer owns each store; others read through its export ports or send it commands, and bulk work never shares a live-serving device.**
   Why: shared files and shared devices split state and let a heavy job slow or corrupt what users are reading.

9. **Measure before optimising or scaling out, and time each part; the slowest case sets the limit, not the average.**
   Why: fixed per-call cost, a hidden proxy, a wrong disk flag or an unneeded computation often outweighs the change you were about to make, and a gain in one size band is not a design.

10. **Make bulk loads deterministic and generational: write a new generation beside the live one, swap when ready, never update the live one in place.**
    Why: reruns from the same source then give the same result, and a bad load can be dropped without touching what users see.

11. **Send work in packs big enough that the work per call outweighs its transfer cost, and cap in-flight calls to any remote service.**
    Why: throughput is jobs in flight over time per job; tiny calls and unbounded fan-out both waste it or overload the peer.

12. **Keep a stateful link to one connection; scale by more calls in flight on it, and never fetch from a source twice.**
    Why: a second connection splits conversation state, and re-fetching a source is impolite and unneeded once you hold the copy.


## problems-and-debugging



1. **Measure at real size and one change at a time before tuning, and again before going live.**
   Why: guessed bottlenecks and unmeasured claims sent teams to fix the wrong thing, and a change that worked on a toy input timed out or ran out of memory at production size.

2. **Trace one item end to end, and read the failing side's own logs and plans, before theorising or patching.**
   Why: causes read off configuration or names were wrong repeatedly, and the third inferred fix failed just like the first two.

3. **Make health and success signals count every failure, including refusals, dead items and silent drops.**
   Why: views showed green while everything was dead, because refusals left no record or a drop was silent, so nobody looked.

4. **Check a thing at its real source of truth, not at a proxy such as a label, a flag, a config file or a cached reason.**
   Why: a feature in code was not live, a health check probed the wrong socket, a start check was answered by another instance, and a stale reason outlived its cause.

5. **Bound every wait, retry, concurrency level and buffer explicitly, and honour the other side's limits.**
   Why: default timeouts killed long jobs, nested retries multiplied calls, unbounded caches grew forever, and ignored retry hints lost whole runs.

6. **Keep identities, keys and versions stable and explicit across restarts, retries and upgrades.**
   Why: counters restarting at one, cursors outliving a wiped store, and caches keyed without the code version made new rows vanish or stale answers survive.

7. **Separate the single writer from heavy work, and give each store one writer.**
   Why: decoding, hashing and encoding inside the writer, or a second writer on one file, throttled throughput or broke consistency.

8. **Never start one process or one query per item; batch, and select keys first then fetch heavy fields by key.**
   Why: per-item process starts, per-hit decodes and whole-table aggregates multiplied cost by the item count or ran out of memory.

9. **Keep interactive work apart from bulk work, and size parallelism from the real ceiling, not from hope.**
   Why: shared pools and servers made interactive latency grow with bulk load, and doubling workers against a service ceiling made things worse.

10. **Test a boundary value from every side: empty, zero, null, text-versus-number, escaped and oversized.**
    Why: a real zero read as false, a text parameter compared as text, unescaped characters in a path, and empty-field matches each produced silent wrong results.

11. **Use one encoding, one parser and one copy per boundary, and hash the stored bytes, not a re-encoded form.**
    Why: copies drifted apart, a re-encoding step changed bytes under the same hash, and a pre-check stricter than its consumer rejected valid input.

12. **Roll changes out compatibly: upgrade readers before writers, keep old and new names for a window, and make checks advisory.**
    Why: a new key or renamed field broke older consumers silently, and a hard version check broke old peers.

13. **A bug is a sample of its class: after the second failure, audit the whole class and build one tested tool.**
    Why: patching one instance at a time repeated the same defect many times in different spots.

14. **Make checks and tests prove they can fail, and read state fields, not output words.**
    Why: a pipe hid a failing step, grepping for "done" matched numbers, and a dry run with a no-op logger hid the warnings a real start printed.

15. **Release locks, slots and resources on every path, and never wake waiters while holding the lock they need.**
    Why: counters decremented after waking, events emitted under a lock, and cancelled calls stranding shared resources caused hangs and deadlocks.

16. **Record every mistake at once, enforce its rule at the step where it happened, and link it to its fix.**
    Why: lessons left in prose were repeated, and unrecorded problems were rediscovered by trial.


## process-and-gates



1. **Put every rule at the action, as a gate that refuses; a written reminder is only the fallback.**
   Why: a rule that lives only in text was broken again and again until a guard at the step itself refused it.

2. **Never chain a commit, push, deploy or long test after a step whose exit status you did not read.**
   Why: a failed write followed by a commit landed conflict markers and broken code; a piped command reports only its last stage.

3. **Stop only your own processes, by pid or working directory, never by a name pattern.**
   Why: pattern kills hit other users' and other agents' work, or the killing shell itself; a waiter matching its own command line never ends.

4. **Treat production as read-only by default; every write needs the owner's word for that exact step, through the repository and its deploy tool.**
   Why: hand edits and one-off fixes on the live system were lost at the next deploy, and containers started there caused incidents.

5. **Start independent work now and in parallel; shared files cost one rebase, not a queue.**
   Why: waiting for an unrelated item to land, or looping over hosts one by one, wasted hours of wall time.

6. **Never poll or wait in the foreground; run long work in the background and wake on its completion event, with every wait bounded.**
   Why: sleep loops hold the session, fill its context, and a lost notice leaves a job nobody is watching.

7. **Search stored decisions before asking the owner; ask only about destructive, production or core-design calls, and turn a denied call into a question.**
   Why: re-asking settled points wastes the owner's time, while routing around a refusal silently hides a real decision.

8. **Ship a change as a second version beside the live one, switch at the next run, and keep the old one until a timed probe passes.**
   Why: replacing a live path in place made most calls fail at once and left no way back.

9. **Make a breaking change in stages: warn for two releases, then refuse; grep every consumer first.**
   Why: a sudden refusal broke configs that used to work, and one missed reader failed open.

10. **Treat any report, summary or audit item as a claim; done means the gate's own green line was quoted and the final review has ended.**
    Why: worker summaries and early done markers led owners to act on unreviewed or red work.

11. **Commit every small step, stage only your own files in your own worktree, and commit before any destructive experiment.**
    Why: a checkout wiped uncommitted work, a shared tree swept another agent's edits into a commit, and failed verification records vanished.

12. **Read secrets by key name only, never pass them as arguments, and rotate any that was printed.**
    Why: line-range reads, process listings and inline watch commands all leaked credential values into logs and output.

13. **Before a deploy, ship and check every file a changed config names, back up, apply, probe the result, and restore on failure.**
    Why: a missing referenced file, an unchecked job file or an unset environment key broke endpoints only after going live.

14. **Review in small async steps: one cheap reviewer per change, one whole-diff review at the end, an adversary for anything that answers pass or fail.**
    Why: per-edit reviews catch what a whole-repo reader misses, while a green gate can hide a broken guarantee.

15. **Write the failing test first for a bug, then the smallest proof that the fix works, and only then the full process.**
    Why: a production fix pushed through the full review lane is slow, and a fix without a red test proves nothing.

16. **Send a cheap read-only scout for any lookup of unknown place or more than two or three calls; give it only the question and the intent.**
    Why: multi-call searches done by the main session fill its context and cost more than a background helper.

17. **Brief every worker the same way: proven base commit, own temp directory, absolute paths, progress line with steps done of total, plain-English rules.**
    Why: unproven bases, shared temp directories and relative paths produced stale branches, deleted scratch files and stray trees.

18. **Keep heavy work and shared caches in order: run builds and gates on a quiet remote host, and never clean a cache that running jobs use.**
    Why: gates flaked under load, load tests distorted other runs, and a cleaned cache failed live builds.


## testing



1. **Treat every flaky test as a missing wrapper around an outside input, and fix the wrapper.**
   Why: a test that passes and fails with no code change reads a clock, port, process, host setting or shared state that is not behind a fakeable port, so rerunning only hides it.

2. **Take real time out of tests: pass time in as an argument and drive it with a fake clock.**
   Why: sleeps, real deadlines and polling waits are the best predictor of flakes, and a pure step that takes "now" as input can be tested with chosen times and no waiting.

3. **Wait on a condition or event, never on a fixed duration.**
   Why: under load a fixed wait either returns stale state or fires too early; a wait on a counter, a channel, a specific timer or a line in a log is correct at any speed.

4. **Know the limits of a fake clock: advance only to timers you name, and keep OS-level waits on wall time.**
   Why: advancing a fake clock can time out calls still in flight, land on an unrelated repeating timer, deadlock a callback, or hang a wait that can never fire on a frozen clock.

5. **Keep test runs bounded and spent once: red once, green once, one final run, and no reruns of unchanged code.**
   Why: a result observed on unchanged code is evidence already; repeating it, looping it or loading the host with burners wastes shared machines and proves nothing for code that has no clock.

6. **While coding, run no tests and commit each small step; at the end run only the impacted tests, then the full suite once.**
   Why: running the whole set after every edit burns the budget, while impacted tests plus repo-wide guards catch the same breakage at the end.

7. **Prove that a test can fail: see it red without the implementation, and break the code it names with a mutant.**
   Why: a regression test that passes without the fix, or stays green when its target is broken, asserts nothing; one killed mutant per task is enough to find vacuous tests.

8. **Read the first failure at its own line before calling a test red or a fix done.**
   Why: a failure in setup, a second error caused by a first, or a status line that says "done" over empty output can all look like the meant assertion; judge by rows and by name, not by counts or status.

9. **Run pipeline steps offline as file in, transform, file out, and fake every external service with a fake that is as strict as the real one.**
   Why: a step that cannot be tested this way has outside state leaking in, and a fake that accepts looser input than the real service hides errors that appear only live.

10. **Make fixtures look like production: same image and versions, same types, samples drawn from real rows, and the same environment.**
    Why: hand-made rows, a different build, or a developer-host program list can make a lab pass while production fails, and a copied fixture can silently drop relations or bind wrong types.

11. **Give each test its own state, and keep unix socket paths and ports under control.**
    Why: shared counters, default clients, process-wide runtimes and fixed ports make parallel tests race; use per-test instances, bind to port zero, hold a port without listening to test refusal, and use a very short temp directory because socket paths are limited to about 100 bytes.

12. **Guard rules with architecture tests that use a shrink-only list of known violations, and test the guard itself with a mutant.**
    Why: a guard that counts direct clock, OS or lock calls ratchets a rule to zero, but one that inspects only direct calls in one function, or counts lines instead of syntax nodes, has blind spots.

13. **After any shared change, search the tests for what it touches before the final run.**
    Why: pinned messages, constants, port lists, golden files, name prefixes and copied literals fail only in the final full run, so grep for every part of the old text and run the compiler check over all test targets.

14. **Test the edges production will hit: empty input, restart on saved state, rollback in both directions, and every target platform.**
    Why: empty bodies crash parsers, labs that wipe state never meet a saved cursor, a version may refuse the other's data, and code that CI never runs on a platform stays untested there.

15. **Use a bounded, hard timeout on every run, and dump a stalled test instead of waiting.**
    Why: a test that needs longer than a few minutes is hung or badly built; send a quit signal to get a stack dump, cap memory and CPU, and bound any child process outside the test because a timeout panic runs no cleanup.


## tools


**1. Read a tool's own help, in full, before the first call; never guess its syntax.**
Why: guessed forms against a live system fail repeatedly, and a cut or grepped view hides the limit, the failing line or the exit code.

**2. Save long output to a file and read it whole; never pipe checks or help through head, tail or a grep.**
Why: a cut shows only the lines it keeps, masks the failing line and the exit code, and can turn a failure into a false pass (for example a broken-pipe status on success).

**3. Make every tool self-describing: it prints usage on a help flag, does nothing destructive when run bare, and a gate refuses a tool without that.**
Why: a script run with a help flag that starts its job, or a stale header comment, teaches the wrong thing and costs a real mistake.

**4. Turn a repeated manual mistake into a shared tool the same turn, keep one index of what each tool does and when to use it, and read the index before starting work.**
Why: a mistake made once and fixed only in memory is made again; a tool with a selftest that a mutant can fail makes the second time impossible.

**5. Prefer the system's own tools and existing utilities over ad hoc shell text tools; before calling something a gap or building a new tool, check what already exists.**
Why: bespoke jq, sed or script steps duplicate a built-in transform, drift from it, and hide the real gap, which is then in the tool rather than the data.

**6. Edit files through one audited edit tool with ranged reads, never through sed, in-place scripts or the generic write tool.**
Why: every unaudited edit path has silently corrupted files, and a single sanctioned path records reads and writes and refuses doubtful plans.

**7. Use a substitution only when its pattern equals exactly the text to replace; for whole lines, multi-line text, groups or escapes, use a plan hunk, and read the result back.**
Why: a substitution replaces only the matched text, has no backreferences or escapes, and rewrites every matching line, so wide patterns eat neighbouring text or hit many rows.

**8. Never plan an edit from a truncated or stale view: read each line whole, read past the end of the block, and re-read after every write to that file.**
Why: line numbers shift after a write and a cut line loses its tail, so inserts land inside another block and replaces drop lines nobody saw.

**9. Anchor every multi-line replace and every insert; give each its own anchor on the exact first line, and prefer anchoring on the next sibling or the block's closer.**
Why: an unanchored or miscounted address overwrites the wrong line, and an insert after a block opener or a doc comment splits or nests the wrong structure.

**10. Verify bytes after writing text that contains escapes, quotes or ampersands; build such characters at run time.**
Why: the call layer, the shell and the edit tool each may decode backslash escapes or mangle quotes, so raw invisible characters reach files without any error.

**11. Never kill processes by a name pattern; stop only your own processes by pid or by working directory with a tool that prints what it stops, and stop a supervisor before its children.**
Why: a pattern matches your own shell, another user's process, or the poller itself, and a surviving supervisor respawns what you killed.

**12. Run long work detached with output to a file and wait in short, bounded steps; a timeout is itself the result.**
Why: a foreground or trailing-ampersand start holds the session or signals completion early, and an unbounded wait on a pipe or poll stalls for its whole limit.

**13. Keep stdin and the working directory under control: close stdin for agent commands, never leave a bare reader before a heredoc, pass no-stdin to ssh in loops, and use absolute paths.**
Why: any command that reads input waits forever, ssh eats a loop's input, and a failed directory change lets the next command run in the wrong place.

**14. Read another system's data through its own tool interface, never by opening its storage files, and check which binary a bare name resolves to before running it.**
Why: direct file access bypasses the owner's rules and corrupts or misreads state, and a same-named script on the path can silently take the call.

**15. Validate the result against the real runtime: check with the released binary of the target version, read the real grammar from the binary, and run a real call rather than only the static check.**
Why: help text can omit keys, a source-built or older version can differ, and static checks pass configs that fail at run.


## situations-and-hooks



1. **Model every recurring moment as a situation: a trigger signature mapped to the rules and example notes that apply.**
   Why: a rule file written as cause -> move (when this happens, do that) is a program the system can run, while a list of prohibitions is just prose nobody reads at the right time.

2. **Fire a situation from two cheap signals: a regex over the prompt words and a regex over the tool call or command.**
   Why: the prompt catches intent before work starts, the command catches the action itself, and together they cover work that never named its topic.

3. **Move a rule to the action: enforce it right before the matching tool call, not as a repeated reminder on every prompt.**
   Why: a rule repeated everywhere becomes noise, while one attached to the step where it was forgotten arrives exactly when it matters.

4. **Escalate in stages: remind first, and only when a reminder is ignored repeatedly, turn it into a hard gate.**
   Why: a gate that fires on a first miss is a false-positive factory, while a gate earned by an ignored reminder has evidence behind it.

5. **Mirror by default, block only where the harm is irreversible or the work needs a precondition; never deny a plain read.**
   Why: reads are safe and denying them stalls the agent, so change behaviour through the system prompt and watch its effect, and keep blocks for writes, destructive commands and unread example notes.

6. **Keep guards cheap and narrow: match on specific work words, do at most a few lookups per prompt, and print only keys, not payloads.**
   Why: a hook runs on every prompt or call, so slowness or a broad match taxes all work and invites people to disable it; showing the top few keys lets the reader choose what to open.

7. **Use retrieval, not a small classifier, and make unmatched failures teach the system.**
   Why: nearest-neighbour search over past notes is predictable and measurable, and a failure with no matching note must be recorded at once as a new problem so its next occurrence is found.

8. **Know who a hook's output reaches: if the model must act, return context for the model, not a message for the human.**
   Why: some output fields are shown only to the person, others only to the model, and some start a new turn, so a misplaced message is silently ignored.

9. **Wire both outcomes of an action: handle failure and denial events as well as success.**
   Why: a hook set that sees only successful calls leaves failed or denied ones open forever, and a denied call is itself a question for the owner that must be asked at once.

10. **Replace polling with events, and make every watcher report only changes and go loud on silence.**
    Why: pollers waste work and bulk updates can flood the receiver, so batch notifications into one summary, wake on a channel, and alert when a progress file goes stale or an agent dies without a result.

11. **Key every piece of guard state by session and verify before assuming ownership.**
    Why: global armed flags, shared dump directories and unowned processes let one session arm, overwrite or kill another, and a child's output must never arm its parent.

12. **Make guards tunable without a code change, and test them with injected state.**
    Why: a switch stored in memory lets a noisy gate be turned off or replaced quickly, and environment overrides for fill level and done state let the test exercise both outcomes.

## Situation examples

- Ask-first: a force push or database drop in a command, or such words in a prompt; move: stop and ask the owner before acting.
- Broken thing: fix, bug, hotfix or red-test words; move: load the debug notes and past lessons for that system before editing.
- Edit: any file write, in-place sed or heredoc write; move: route it through the single audited file tool.
- Merge: git merge, commit, rebase, push or worktree add; move: show the merge checklist and the lessons forgotten at that step.
- Agent brief: a call that sends a message to a sub-agent or remote agent; move: check the brief against the standing rules before it goes out.
- System data: a command opening a database file directly; move: use that system's own tools or API, and diff the live config against the example.
- Search or vector work: engine words such as mapping, tokenizer, embedding or chunk; move: read that engine's example note first, deny the work until then.
- Config: a call that writes or runs with a compose file, network definition or env file; move: read the config notes and check ports, users and paths.
- Debug or slowness: trace, benchmark, latency or bottleneck words, or strace and perf commands; move: measure first, profile before changing.
- Short reply: a one-letter or shorthand answer from the owner; move: state how it was read and ask once before treating it as a go-ahead.
- Wake: session start, a compaction or a clear; move: dump memory, read all pages in parallel, read recent conversation, record the loaded state.
- Repeated failure: the same error with no matching note, more than three times; move: say plainly that the same thing keeps failing and record it.

