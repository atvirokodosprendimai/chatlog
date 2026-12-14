# Help run in words (written before the code)

Why: the first-use help of a tool (role `first_tools`, internal/hookon/firsttools_words.md) must show the help of the
binary the agent will really run: the one on the agent's own host, found through the agent's own PATH. Run inside the
chatlog server, it ran the server host's binary with the server's PATH and HOME: an agent on another host got the
help of another binary, or "not found" for a tool the server's PATH does not hold. So the server only plans what to
run (hookon.Plan and hookon.Decide, the counters, the rows), and the `chatlog hook` client, which runs on the
caller's host as the caller, runs the planned argv and adds the text to what the hook prints. This package is that
client-side piece. It does not import internal/hook: the server and the client meet only in hookon's types.

Shape. The logic is the pure T in internal/helprun/domain (Deadline, Turn, Merge: one In and one Out each, table
tests). internal/helprun is the thin shell with the same exported API: it holds the port (Real), reads the clock, runs
each planned argv the T lets through and says the results; translate.go maps hookon's values into the T's In.

## Exec (the port): one program run

`Exec func(ctx, ExecIn{Argv, Dir, Deadline}) ExecOut{Output, Exit, NotFound, Timeout}`; `Real(Env{Path, Home}) Exec`
is the real one, a test passes a Fake.
- The words as given: no shell, stdin empty, stdout and stderr as one, the first 64 KiB of it kept.
- The environment is exactly `PATH=<Env.Path>` and `HOME=<Env.Home>`: the two values the hook process holds, passed in
  by its caller. Real never reads the process environment itself, so a test proves the PATH used is the one given.
- A bare program name (no `/`) is looked up in `Env.Path` only: each absolute directory of it in order, the first
  regular file this user may execute (access X_OK). An empty or relative entry is skipped (a help never runs from the
  current directory). Not found there: `NotFound`, nothing started. An absolute name is run as written; a relative
  name with a `/` (`./x`, `bin/x`) is `NotFound`, never resolved against the working directory.
- `Dir` is the event's cwd; it is used only when it is an existing directory, else the hook's own directory.
- Its own process group, killed a little (0.5 s) before `Deadline` (or when ctx ends) so the wait for its output ends
  inside the deadline, and killed again after the run whatever came of it (a child left behind holding the output).
  A zero `Deadline` is no deadline of its own (ctx alone bounds it).
- Out: `Timeout` when the run failed and the deadline or ctx had ended (a program that ended on its own just before
  keeps its result); `NotFound` when the program is not there; else the exit code (an exit whose child kept the output
  open past the wait keeps its own code; a run that could not start, or was killed by a signal, is -1).

## Step (pure but for the port): the planned runs, run

`Step(ctx, StepIn{Runs, Exec, Now, Home, Dir, Cap, Until}) StepOut{Context}`
- `Runs` is what hookon.Decide planned (on the server, or a local handler): per tool, its argv lines and `NotRun`.
- One deadline for all runs of the call: `Now()` read once at the start, plus `Budget` (4 s), or `Until` when it is
  set and earlier (`chatlog hook` sets it 8 s after the hook started: Claude Code kills a hook at 10 s, and git, the
  forward and the server's work come before).
- Per run, per argv, in order: a `NotRun` from the plan is kept and nothing runs; else an argv not in the help shape
  (hookon.HelpArgs: one help word, then flags only) is `NotRun "not a help line"`: a run that came over the wire is
  never more than a help call; else a line whose turn comes at or after the deadline (`Now()` not before it) is
  `NotRun "deadline"`, never started; else an argv[0] starting `~/` is the caller's `Home` + `/` + the rest (a
  trailing `/` of Home dropped), and with `Home` "" it is `NotRun "no home directory"`; else it runs through `Exec`
  with `Dir` and the deadline. The input is never changed: a made path is a new argv.
- Then the text is hookon.Say(`SayIn{Results, Cap}`): the same words, cleaning and cap as before the move.
- No runs: Context "".

## Merge (pure): the text added to what the hook prints

`Merge(MergeIn{Out, Event, Context}) (MergeOut{Out}, error)`; `Out` is the one JSON line the hook printed, maybe empty.
- `Context` "": `Out` unchanged, byte for byte.
- `Out` empty (or only white space): one line
  `{"hookSpecificOutput":{"additionalContext":<Context>,"hookEventName":<Event>}}`, as the server writes it.
- `Out` holding an object `hookSpecificOutput`: its `additionalContext` becomes the old text + newline + `Context`
  (or `Context` when there was none or it was ""); every other field, a deny's `permissionDecision` and its reason
  among them, is kept as it was.
- `Out` that is not one JSON object, has no object `hookSpecificOutput`, has an `additionalContext` that is not a
  string, or has a top-level `decision` (a Stop block, which has no context field): `Out` unchanged and an error
  saying why, for the caller's log. The help is lost for that call; the hook's own answer never is.
- A changed `Out` is written as json.Encoder writes it: keys sorted, one line, ending in a newline.

## PROMISE

- The first-use help runs on the caller's host with the caller's PATH and HOME: the program found is the one the
  caller's PATH finds, and `~/` is the caller's home.
- No program is run that the plan does not name; nothing runs after the shared deadline.
- What the hook printed reaches Claude Code unchanged unless the help adds text, and a deny or block is never lost to it.

## DEFERRED

- A `~/` program with no HOME on the caller: the server counts the tool as run anyway (it planned with its own view
  of home), so this session will not see that help again. Accepted: a caller with no HOME is rare and the call says
  `not run (no home directory)`.
- An old client with a new server (or the reverse) during an upgrade: the help is not shown, the hook still answers.
