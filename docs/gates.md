# Gates: a refused call or a blocked stop, from notes

Up: index.md

The hooks can refuse a tool call (`PreToolUse` answers `permissionDecision: deny` with the reason) or block the end of a
turn once (`Stop` answers `decision: block`) when the session skipped a step it owes. Each gate is **off** until a note
turns it on, and its patterns and numbers are notes too, so a gate is a `kv_write`, never a code change. They replace
per-machine scripts (a wake guard, a role guard) with one mechanism that every install has.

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
| `wake` | PreToolUse | a changing call while a wake is owed (`sit/<g>/armed` with no later `done`) and the context used is under `below` % | reads; the wake's own commands (`pass`); a `kv_write` that sets only `sit/` keys (the done key); a subagent's call |
| `act` | PreToolUse | the first changing call of a turn (`tool`, or a Bash command matching `bash`) before any recall | after a `recall` tool or a `scout` agent in the turn; an agent of a type in `agents`; a prompt matching `skip` |
| `look` | PreToolUse | the N+1th search by hand in a turn (a Bash command whose first line matches `bash`); the Nth gets a reminder | after a `scout` agent in the turn; a command matching `pass`; a subagent's calls, never counted |
| `lookmcp` | PreToolUse | the same, for lookup tools (`tool`) | as `look` |
| `recall` | Stop | the end of a turn whose prompt matches `ask` and that made no recall | once: `stop_hook_active` lets the stop through |

At or over `high` % of the context, N is `nhigh` (`look`, `lookmcp`). The context is the main thread's, from its
transcript, against `hooks.context_window`. A subagent is judged by its own transcript (`<session>/subagents/agent-<id>.jsonl`);
when that cannot be named or read its gates pass, and the miss is logged.

A turn starts at the last user entry the person typed: entries the harness puts in the person's role (a background task's
notification, a subagent's hand-back, hook feedback, any text opening like `machinePrefixes`, or an `origin` that is not
`human`) do not start one, so a recall made before them still counts. The one answer is `transcript.Injected`, which the
chat record uses too.

## Parameters and their defaults

Tool patterns match the whole tool name; `bash`, `pass`, `ask` and `skip` are searched case-insensitively, per line;
`scout` and `agents` are comma lists of subagent types; an empty value is a pattern that matches nothing.

| Gate | Parameter | Default |
|---|---|---|
| wake | `below` | `15` (percent, 0 to 100) |
| wake | `tool` | `Write\|Edit\|MultiEdit\|NotebookEdit\|mcp__.*__mrw_write\|mcp__.*__kv_write` |
| wake | `bash` | `\bmrw\s+(-C\s+\S+\s+)?write\b\|\bgit\b.*\b(push\|commit\|merge\|rebase\|reset\|checkout -b)\b\|\bscp\b\|\brm +-r\|(^\|[^0-9&>])>>?\s*(~\|/[^d\s])` |
| wake | `pass` | `\bchatlog\s+wake\b[^;&\|\n]*` (cut out of the command before `bash` is tried) |
| act | `tool` | `Write\|Edit\|MultiEdit\|NotebookEdit\|Agent\|Task\|mcp__.*__mrw_write` |
| act | `bash` | `\bgit\s+(-C\s+\S+\s+)?(commit\|push)\b\|\bmrw\s+(-C\s+\S+\s+)?write\b` |
| act | `recall` | `mcp__chatlog__(kv_search\|chat_search\|kv_read\|chat_get\|chat_tail)` |
| act | `scout`, `agents`, `skip` | `scout`, `scout,human`, none |
| look | `bash`, `tool` | `^\s*(timeout [0-9]+ +)?(grep\|rg\|find\|git grep)\s`, none |
| lookmcp | `tool`, `bash` | `mcp__chatlog__(chat_search\|chat_get\|kv_search)`, none |
| look, lookmcp | `n`, `high`, `nhigh`, `pass`, `scout` | `3`, `30`, `1`, none, `scout` |
| recall | `recall`, `ask`, `scout` | `mcp__chatlog__(kv_search\|chat_search\|kv_read)`, `\?`, `scout` |

## Invariants

1. No gate note, no change: every hook answers byte for byte what it did before gates existed. A call that no gate looks
   at reads nothing more than the notes it already read (one read serves karma and the gates).
2. A `kv_write` that only turns gates off (sets `hook/gate/<n>` to `off`, or deletes gate notes) is never refused: a note
   written by a prompt-injected agent cannot lock the session out of the write that undoes it. A write that also moves a
   counter (`inc` or `dec` with a key, docs/kv-counter.md) is not only a turn-off, so a gate may judge it (2026-12-10; the
   check is one function, `gate.Loosens`, shared with the hook notes, docs/hooks.md "Hook notes").
3. A refused call is still recorded, its tool row closed with `[refused by chatlog gate <name>]`.
4. A hook still exits 0; a gate's read that fails is logged and the call passes.

## Not promised

- The gates judge from the transcript's tail (the last 4 MB) and the notes; they cannot see what a tool will do.
- An older binary does not read `hook/gate/` notes and gates nothing, and nothing of the gates is in a file it reads
  differently: a rollback keeps working on the same data dir and config.
