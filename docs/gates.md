# Gates: a refused call or a blocked stop, from notes

Up: index.md

The hooks can refuse a tool call (`PreToolUse` answers `permissionDecision: deny` with the reason) or block the end of a
turn once (`Stop` answers `decision: block`) when the session skipped a step it owes. Each gate is **off** until a note
turns it on, and its patterns and numbers are notes too, so a gate is a `kv_write`, never a code change. The notes live
under the hooks role's prefix (`hook/` by default, docs/system.md): `<hooks>gate/<name>`; the examples use the default.
The agent types that count and pass are the roles `gate_helper` and `gate_helpers` (none by default), and every refusal's
words are a system text (`gate-wake`, `gate-act`, `gate-recall`, `gate-look-note`, `gate-look-deny`).

## Turning one on

```
kv_write set: {"hook/gate/act": "on"}            # this project; global/hook/gate/act for every project
kv_write set: {"hook/gate/look/n": "4"}          # a parameter; without it the default below holds
kv_write set: {"hook/gate/act": "off"}           # off again (a write like this is never refused, by any gate)
```

There is no `hooks.off` piece for the gates (an older chatlog would refuse a `config.json` that names one): each gate is
turned off by its own note, `hook/gate/<name> = off`. A value that is neither `on` nor `off`, a parameter a gate
does not have, a pattern that does not compile or a number out of range keeps that gate **off** and is named at the next
prompt in `kv rules NOT read`; `chatlog doctor` lists the gates in force and the notes that do not read.

## The gates

| Gate | Event | Refuses / blocks | Passes |
|---|---|---|---|
| `wake` | PreToolUse | a changing call while a wake is owed (`<situations><g>/armed` with no later `done`) and the context used is under `below` % | reads; the wake's own commands (`pass`); a `kv_write` that sets only keys under the situations role (the done key); a subagent's call |
| `act` | PreToolUse | the first changing call of a turn (`tool`, or a Bash command matching `bash`) before any recall, only with `autorecall` off; with it on (the default) nothing is refused: the gate searches memory itself over the action's text and the call passes with one line `memory (act gate recall): <keys>` (or `none found for this action`, or `not searched (<why>)`) | after a `recall` tool or an agent of a `scout` type in the turn, or the call that starts one; an agent of a type in `agents`; a prompt matching `skip`; with `autorecall` on, every acting call after the turn's first (searched once a turn) |
| `look` | PreToolUse | the N+1th search by hand in a turn (a Bash command whose first line matches `bash`); the Nth gets a reminder | after an agent of a `scout` type in the turn; a command matching `pass`; a subagent's calls, never counted |
| `lookmcp` | PreToolUse | the same, for lookup tools (`tool`) | as `look`; when `act` is on and the prompt does not match act's `skip`, the turn's first recall (the first call act's `recall` matches), when it is a lookup, is not counted (`look` too) |
| `recall` | Stop | the end of a turn whose prompt matches `ask` and that made no recall | once: `stop_hook_active` lets the stop through |

At or over `high` % of the context, N is `nhigh` (`look`, `lookmcp`). The context is the main thread's, from its
transcript, against `hooks.context_window`. A subagent is judged by its own transcript (`<session>/subagents/agent-<id>.jsonl`);
when that cannot be named or read its gates pass, and the miss is logged.

A turn starts at the last user entry the person typed: entries the harness puts in the person's role (a background task's
notification, a subagent's hand-back, hook feedback, any text opening like `machinePrefixes` or a line of the system text
`machine-prefixes`, or an `origin` that is not `human`) do not start one, so a recall made before them still counts. The
one answer is `transcript.Injected`, which the chat record uses too.

Where the turn is read from (one reader for every verdict, `know.TurnFrom`, internal/know/domain/turnsrc_words.md): with
the `tools` piece on and a session id, the session's own hook rows win when they hold a prompt the person typed after
the session's last Stop row that was not blocked: the hook saw this turn begin, and a transcript can only be at it or
behind it (one behind still holds the previous turn, whose recall must not let this turn's Edit through). Otherwise the
transcript's turn when it holds one (a turn begun only by a harness frame continues the person's turn there); else the
rows; else nothing, and the gate passes. The rows' turn is every row after that Stop row (a stop a hook blocked is
marked `[stop blocked]` on its row and ends no turn), so a second prompt row in the middle of a turn (a queued message)
does not cut it and a missing prompt row does not lose it. Its prompt is the transcript's when the transcript is at
this turn (its prompt, stored as a row would be, equals the last typed prompt row), else the last typed prompt row. That
is also the turn of a session with no transcript (a harness that sends no `transcript_path`): its gates and deny notes
judge instead of passing. A subagent's call never reads the rows (they carry no agent). Limits of the rows' turn: a tool
input longer than the field cap is kept as text (an Agent call's type after a long prompt is not seen), a call with no
`tool_use_id` is two rows, and a subagent's calls count in the main turn (a subagent's recall lets the main thread's
next call through); a stop whose row was never written leaves its calls in the next turn. With no row source (the
`tools` piece off, or no session id) a transcript behind the hook is still believed: keep the `tools` piece on. A
harness with neither a transcript nor rows gets no verdict: its calls pass, never all refused.

## Parameters and their defaults

Tool patterns match the whole tool name; `bash`, `pass`, `ask` and `skip` are searched case-insensitively, per line;
`scout` and `agents` are comma lists of subagent types; an empty value is a pattern that matches nothing.

| Gate | Parameter | Default |
|---|---|---|
| wake | `below` | `15` (percent, 0 to 100) |
| wake | `tool` | `Write\|Edit\|MultiEdit\|NotebookEdit\|mcp__.*__kv_write` |
| wake | `bash` | `\bgit\b.*\b(push\|commit\|merge\|rebase\|reset\|checkout -b)\b\|\bscp\b\|\brm +-r\|(^\|[^0-9&>])>>?\s*(~\|/[^d\s])` |
| wake | `pass` | `\bchatlog\s+wake\b[^;&\|\n]*` (cut out of the command before `bash` is tried) |
| act | `tool` | `Write\|Edit\|MultiEdit\|NotebookEdit\|Agent\|Task` |
| act | `bash` | `\bgit\s+(-C\s+\S+\s+)?(commit\|push)\b` |
| act | `recall` | `mcp__chatlog__(kv_search\|chat_search\|kv_read\|chat_get\|chat_tail)` |
| act | `scout`, `agents`, `skip` | the role `gate_helper`, the role `gate_helpers` (both none by default), none |
| act | `autorecall` | `on` (`off`: the refusal of before, except an agent start of a `scout` type, which always counts as the recall; a value neither `on` nor `off` is a bad note: the whole act gate stays off and the key is named at the next prompt, as for any bad parameter) |
| look | `bash`, `tool` | `^\s*(timeout [0-9]+ +)?(grep\|rg\|find\|git grep)\s`, none |
| lookmcp | `tool`, `bash` | `mcp__chatlog__(chat_search\|chat_get\|kv_search)`, none |
| look, lookmcp | `n`, `high`, `nhigh`, `pass`, `scout` | `3`, `30`, `1`, none, the role `gate_helper` |
| recall | `recall`, `ask`, `scout` | `mcp__chatlog__(kv_search\|chat_search\|kv_read)`, `\?`, the role `gate_helper` |

A tool a setup writes with (a file tool of its own) is added to `tool` or `bash` by a note, e.g. `hook/gate/act/bash`.

## Invariants

1. No gate note, no change: every hook answers byte for byte what it did before gates existed. A call that no gate looks
   at reads nothing more than the notes it already read (one read serves karma and the gates).
2. A `kv_write` that only turns gates off (sets `hook/gate/<n>` to `off`, or deletes gate notes) is never refused: a note
   written by a prompt-injected agent cannot lock the session out of the write that undoes it. A write that also moves a
   counter (`inc` or `dec` with a key, docs/kv-counter.md) is not only a turn-off, so a gate may judge it (the
   check is one function, `gate.Loosens`, shared with the hook notes, docs/hooks.md "Hook notes").
3. A refused call is still recorded, its tool row closed with `[refused by chatlog gate <name>]`.
4. A hook still exits 0; a gate's read that fails is logged and the call passes.
5. act's autorecall (internal/gate/autorecall_words.md) never refuses and never grants: its answer is
   `hookSpecificOutput` with `additionalContext` and no `permissionDecision` (an `allow` would skip Claude Code's own
   permission prompt). It searches the notes under the knowledge role's prefixes and the tools shelf (none set: every shelf) as a rag does: by words in the store
   (hookon.WordScore) and by meaning through the server when it answers within the recall budget, at most 3 keys at
   score 0.70 or over, with the action's text cut to 2000 bytes: an agent's description and prompt, a command, a
   write's path and content (the input's JSON for a tool it does not know; the tool's name when the input has no text).
   The whole search (words and meaning) runs within 1500 ms, a deadline one PreToolUse shares with the hook notes'
   rags (act's meaning search takes at most 750 ms, the rags the rest); it reads this project's and the global notes,
   never a used project's; a search that fails or runs out is logged and the call
   passes with `not searched (<why>)`. The turn's mark is the transcript itself: an acting call BEFORE this one in the
   turn (up to the entry with this call's tool_use_id; a call the transcript does not hold yet comes after all of it)
   means the search ran, so nothing new is written; of parallel acting calls the first is searched; a call with no
   tool_use_id is always searched. Limit: an earlier acting call that never reached the search (refused by the wake
   gate or the permission system), or that a later gate or a hook note refused, or whose search failed, still marks
   the turn: the next acting call is not searched.

## Not promised

- The gates judge from the transcript's tail (the last 4 MB), or with no transcript from the session's newest 2000 hook
  rows, and the notes; they cannot see what a tool will do.
- An older binary does not read `hook/gate/` notes and gates nothing, and nothing of the gates is in a file it reads
  differently: a rollback keeps working on the same data dir and config.
