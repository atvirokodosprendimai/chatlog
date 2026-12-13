# First-use help in words (written before the code)

Why: an agent uses a tool from what it remembers of tools that share the name, and guesses a flag. The tool's own
instructions are one command away, and a rule in text ("read the help first") fades as the context grows. So the hook
shows the help itself, at the first call that uses the tool in a session, and never again in that session.

This is not a hook note (`hook/on/...`): a note reads a count after the event's write, and here what is written depends
on what was read. It is a piece of its own in the PreToolUse hook, beside the notes, in three pure steps on the server;
the port that runs the help is the `chatlog hook` client on the caller's host (internal/helprun), with its own PATH and HOME.

## The registry

- The role `first_tools` (docs/system.md; kind prefix, optional, default `-`: off) names a prefix. Each note under it is
  one tool: `<prefix><name>` (one segment). The role note is a system note: the switch is the person's, never a
  note the agent writes by the way.
- The value is the tool's command word: one word, no space, no `/` (`mytool`, `run-check.sh`).
- The body is the tool's help commands, one per line, at most 3; blank lines and lines starting with `#` are skipped.
  A line is split on whitespace into words (no quotes, no variables: a line is never given to a shell). A line counts
  only in the help shape: its first word, or that word's base name, is the value; its second word is exactly one help
  word, `instructions`, `--help`, `-h` or `help`; then at most 3 more words, each starting with `-` and made only of
  letters, digits, `-` and `=` (`mytool instructions --core`). Any other line (`env rm -rf /tmp/x help`, `bash -c id
  help`, `git -c a=b help`), a fourth line, a value that is not one word, and a note with no line that counts, are
  skipped and named (Bad).
- Two notes with the same value are one tool: the first by key is kept, the rest named. Notes are read as any note is:
  the project's own over the global one of the same key. No tool name is in the code: the registry is the only list.
- With the role off (no prefix), the hook reads nothing more than before and answers byte for byte as before.

## Plan (pure): which tools this call uses

`Plan(PlanIn{Registry, Prefix, Command, Session, Agent}) PlanOut{Uses, Keys, Bad}`
- `Registry` the notes under `Prefix` with their bodies; `Agent` the event's agent id, "" for the main thread.
- `Use{Name, Word, Written, Help, Key, Hash, Lines}`: the note's name, the tool's word (its value), the command name as
  written in the call, whether the call holds a help call of it, its counter key, the sha16 of its word, its help lines.
1. The simple commands of the call, as `Commands` (internal/shellwords/command_words.md) gives them: each one's command name (the word in
   command position: after assignments, keywords and runners, the same logic `Words` keeps names by, one
   implementation) and its words (values, the redirections and their targets left out). Quoted text and heredoc
   bodies are not commands; a command inside `bash -c`, `eval`, `$(...)` or a heredoc fed to a shell is.
2. A tool is used when a simple command's command name is its value, or a path whose base name is its value
   (`~/bin/x.sh`, `./mytool`). Only the command name counts, never an argument: `cat ./mytool`, `ls /x/mytool`,
   `git add sub/mytool` and `grep mytool f` are no uses. A lookup is no use either: `command -v mytool` and
   `command -V mytool` (`Commands` gives no command for the looked-up name; `command mytool x` runs it, a use), and
   `type`, `which`, `hash mytool` name it as an argument. A function definition `mytool() {...}` or `mytool () {` is
   no use of `mytool`; the commands of its body are read as any are.
3. A use is a help call when one simple command's words, word for word, equal one of the tool's lines (the first word
   compared by base name; redirections are not words, so `mytool --help 2>&1` and `mytool --help > f` are help calls).
   A help call that may not run (`false && mytool instructions`) still counts at PreToolUse: accepted, the hook judges
   the line, not its outcome.
4. The counter of a tool is per session and agent: `counter/hook/first-tools/<sha16 of session + NUL + agent>/<sha16 of
   value>` (a NUL between them, so no two pairs share a key; a subagent, whose context is fresh, gets the help too).
   No session id: no uses (nothing can be counted). A session id that is not `^[A-Za-z0-9-]{1,64}$`, or an agent id
   that is not `^[A-Za-z0-9-]{0,64}$`, turns the piece off for the call (no NUL ever reaches a key's hash input). Keys:
   the counters of the used tools, in the uses' order.
- Bad is returned only when the call uses some tool: a call that names none is not slowed by a registry's faults.

## Decide (pure): what to run and count

`Decide(DecideIn{Plan, Counts, Denied}) DecideOut{Runs, Moves, Rows}`
- `Run{Tool, Argv, NotRun}`: the tool's name, one argv per help line, and why it is not run ("" when it is: Decide
  always leaves it "", the client sets it for a line it does not start). `Row{Tool, Input}`: one `HookOn` row.
- Counts are read before any write of this piece (one sum read). A call another note or a gate refused never reaches
  the piece: the hook does not call it, so no registry is read and nothing is summed, run or counted (the help is
  shown with the call that goes on). `Denied` stays Decide's own guard of the same rule.
- A help call: its counter goes up by one; nothing is run.
- A use whose counter is 0: a run, and its counter goes up by one. The program of each line: the command name as
  written when it is absolute, or starts with `~/` (kept as written: the client that runs it makes `~/` its own HOME,
  so the server never needs a home directory; such a use always counts, and a client with no HOME says it is not run,
  internal/helprun); else (a bare name, or a relative path such as `./mytool` or `sub/mytool`) the tool's bare word,
  found through the client's PATH. Then the line's other words. The client runs a line only in the help shape
  (`HelpArgs`), whoever planned it: a planned argv that is not one is said `not run (not a help line)`.
- A use counted already: nothing. At most 3 tools are run for one call, each at most 3 lines (3 x 3 runs at most): the
  rest wait for their next call (counter left at 0). A line cut by the deadline (below) stays counted: accepted, the
  help is not shown again in that session.
- Rows: one `HookOn` row per tool that moved, tool `first/<name>`, input `run key=<hash>` or `count key=<hash>`.

## The run (the port) and Say (pure)

- Order: the server writes the counter moves first, then answers the runs (`hook.Answer.Runs`, over the socket
  `first_runs`, internal/api.FirstRun), then the client runs them and says the text. A hook that dies between them
  loses the help for that session (accepted: the next session shows it). A failed registry read, sum read or counter
  write answers no runs.
- Two calls of one session at once can both read 0 and both run: the help shows twice (accepted; never zero times).
- The server never starts a program. The port is the client's (internal/helprun, in `chatlog hook` on the caller's
  host, a Real and a Fake): it runs words as given, no shell, the event's cwd when it exists, stdin empty, an
  environment of its own PATH and HOME only, a leading `~/` made its own HOME, its own process group killed when time
  runs out. All runs of one call share one deadline: 4 seconds after the client's clock read, or 8 seconds after the
  hook started when that comes first (`chatlog hook`, hookHelpEnd): Claude Code kills a hook at 10 seconds
  (internal/install.HookTimeout), and git, the forward and the server's notes come before, so a slow help never gets
  the whole hook killed (a note's deny with it). The real port kills the group a little before the deadline so its
  wait for the output ends inside it, and kills the group again after the wait whatever came of it (a help that left a
  child behind holding the output). A line whose turn comes after the deadline is not run, never started.
- Versions: an older client ignores `first_runs` (its JSON decode drops an unknown field): no help is shown, the call
  goes on (fail-open). An older server sends none: its `out` already holds the help it ran itself.
- The server's printed answer (`out`) holds no help text: the client adds the said text to the context of what it
  prints (internal/helprun). Both paths of `chatlog hook` (forwarded, and local with no server) call `hook.RunAnswer`
  and run the runs; `hook.Run`, which prints and returns nothing more, drops them and has no such caller.
- `Say(SayIn{Results, Cap}) SayOut{Context}` (the client calls it); `Result{Tool, Argv, Output, Exit, NotFound, Timeout, NotRun}`. Per run
  `first use of <name> in this session: <words>` then its output (stdout and stderr as one, many tools print their
  help on stderr); an exit not 0 keeps the output under the line, the line ending ` (exit N)` (many tools print their
  help and exit 2); an empty output, not found, a timeout or not run is one line naming the command and why. The whole
  text, the head lines too, is cleaned: control bytes, terminal escapes (CSI, and whole OSC, DCS, APC, PM and SOS
  strings), format characters (bidi overrides, zero-width), the line and paragraph separators U+2028 and U+2029, the
  next line U+0085 and the tag block U+E0000-E007F removed; a newline or tab
  in a head line's words is a space. It is cut to the cap (one for all runs; `Cap` 0 is the hooks' default cap, never
  unlimited).

## Why running a command from a note is safe enough

- Who writes a registry note: anyone who can write the notes, the session's own agent included (a kv write through
  MCP), and a `global/` note reaches every project. `chatlog kv lock` makes a prefix append-only, which refuses a delete
  but not a set: it is no guard against a planted note. The role note itself is under `system/`, which an MCP write
  cannot touch: only the person turns the piece on.
- So a note cannot name a program: the program run is the tool's own word, the one the agent's call runs as its command
  name (through PATH, or that absolute or home path as written). A note only chooses the help arguments, held to the
  help shape (one help word, then flags only), with no shell, no variables, a two-variable environment, bounded in
  time and bytes.
- What is left: the run happens before the call's own permission check, outside its sandbox, with the person's rights;
  a program that does work on `--help` or `help` does it; the output enters the model's context as text the hook ran
  (an injection path, as any tool output is). The piece is off until the person names a prefix.

## PROMISE

- With the role on, the first Bash call of a session (or of a subagent) that runs a registered tool as a command gets
  that tool's help in its context, run by the hook; later calls do not; a help call the agent runs itself counts as seen.
- A tool's name inside quoted text, a heredoc body, or as an argument is no use of it.
- The hook runs no program the call does not run as a command name.
- With the role off, every answer is as before.

## DEFERRED

- Deps.FirstTools overrides the role's prefix for a caller that has its own (a test); "" reads the role.
- The said line is a plain default text; it becomes a `system/text/` note once the text table holds it.
- Other tools than Bash (an MCP tool of the same program), quotes in a help line, a deny instead of the run (refuse until
  the help is read): later, as their need shows.
- A help lost to a compaction (the session id stays, the text goes).
- A write lock for the registry (a role under `system/`, or a lock that refuses a set): the person's choice.
- Runners that take the program as an argument (`xargs`, `find -exec`, `watch`, `env -S`, `ssh`, `chroot`, `su -c`,
  `parallel`, `exec -a`): their program is no use, so the help waits for the next direct call of the tool.
- A written path that is neither absolute nor `~/` (`~user/x`, `$HOME/x`) runs the bare value through PATH, which may be
  another file than the one the call names: by design, the hook never runs a program from a variable or another home.
