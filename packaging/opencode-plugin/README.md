# chatlog for opencode

An opencode plugin that gives opencode sessions chatlog's hooks: the prompt clock and wake digest, hook notes
(`hook/on/...`), karma situations, gates and the tool-call record. It holds no hook logic of its own. Each opencode
hook is translated into the JSON a Claude Code hook gets on stdin, piped through `chatlog hook EVENT` (the same
command Claude Code runs), and what that command prints is applied back to what opencode lets a plugin change.

```
opencode hook -> translate (pure) -> chatlog hook EVENT (stdin JSON, stdout answer) -> apply (pure) -> opencode output
```

`chatlog hook` already finds the server's socket, names the project from the cwd (root commit, `path:<root>` or
`CHATLOG_PROJECT`), forwards the event to `POST /hook`, falls back to the local store when no server answers, keeps
its own 3 s budget and logs failures to `hooks.log`. The plugin copies none of that.

## Two plugin APIs, one plugin
opencode changed its plugin API between 1.x and 2.x. The plugin ships both entries over the same pure parts:
- opencode 2.x (`index.ts` -> `src/server.ts`): a plugin is a directory; opencode loads `<dir>/server` or `<dir>/index`
  and wants `export default { id, setup(ctx) }`. Proven against opencode 2.1.4.
- opencode 1.x (`src/v1.ts`): a module whose named export returns the 15 named hooks (`@opencode-ai/plugin` 1.19).
  Tested offline against the 1.19.4 type shapes only; no 1.x binary was run.

## Promise
Once the plugin is loaded (and `chatlog` is on PATH, or `CHATLOG_BIN` names it):
1. Every opencode session start, prompt, tool call (before and after) and, on 2.x, failed tool call is recorded in
   chatlog's store, under the project of the session's directory, as the Claude Code events below. On 2.x also
   compaction; on 1.x also idle, compaction and session delete. A 1.x failed tool call reaches chatlog as its
   `tool.execute.after` (PostToolUse) only, and a 1.x subagent's session start is not sent (its idle is, as
   SubagentStop).
2. On 2.x a session's SessionStart reaches chatlog before any other event of that session: the first prompt or tool
   hook of a new session id starts it, and every hook of that session waits for that one start to finish, so parallel
   tool calls of a new session cannot overtake it. A `context` or `compaction` hook of a session not seen yet starts
   none. A start chatlog did not take (no binary, a timeout) is not sent again for that session; a session pushed out
   of the last 1000 seen (see 6) is new again when it comes back. On 1.x SessionStart is opencode's `session.created`
   event, and opencode does not order it before the session's other hooks.
3. What chatlog answers reaches the model: a tool call's context is appended to that call's output; a 2.x prompt's and
   session start's context is held and placed in the system prompt at the session's next `context` hook (before the
   next model step), so it reaches the model only if that hook fires; on 1.x as the table says.
4. A `PreToolUse` refusal chatlog prints stops the opencode tool call: the plugin throws an Error with the refusal's
   reason (a refusal without a reason still refuses, with a stock reason), which opencode shows to the model as the
   call's error. Today chatlog prints a refusal (a gate, a deny note) only when it can read the session's turn from a
   Claude transcript, which opencode does not have (see limits).
5. The plugin never breaks a session: no `chatlog` binary, a non-zero exit, an answer that is not one JSON object, or
   a call past its bound (`CHATLOG_OPENCODE_TIMEOUT_MS`, default 5000; a value that is not a number above 0 and at
   most 2^31-1 ms takes the default) adds nothing from that call (context held earlier for that point is still
   placed) and logs one line. A failed run's line is logged once until chatlog answers again, so an outage logs once
   and the next one again; an answer's own line (not one JSON object, a `systemMessage`) once per plugin load; the
   lines remembered are capped at 256 per kind. The log is opencode's own on 1.x (`client.app.log`); 2.x gives a
   plugin no logger, so there it is stderr. A call ends at its own exit (stdout drained for at most 100 ms, so a
   process that inherits the pipe cannot hold it); an answer over 1 MiB is not read further but dropped whole (the
   child is killed).
6. The plugin's memory stays bounded however long opencode runs: the sessions it has seen, the context it holds per
   session and per tool call, and the 1.x subagent ids are each capped (1000 keys, the least recently written evicted;
   64 KiB of held text per key, the newest kept; at most about 2 x 1000 x 64 KiB of held text), and on 1.x
   `session.deleted` drops what that session holds at that moment (a hook of it still in flight may hold a little
   more, until the cap evicts it). A tool call's held context is keyed by session and call id.

## Event map
| chatlog event (Claude Code name) | opencode 2.x | opencode 1.x | what the answer may change |
|---|---|---|---|
| SessionStart | first `prompt` or tool hook of a session id (not `context`, not `compaction`) | `event` session.created | context held for the next system prompt |
| UserPromptSubmit | `session.hook("prompt")`: `prompt.text` | `chat.message`: the text parts | 2.x: next system prompt; 1.x: an added text part |
| PreToolUse | `tool.hook("execute.before")` | `tool.execute.before` | deny: throw Error(reason); context: appended to that call's output |
| PostToolUse | `tool.hook("execute.after")`, status completed | `tool.execute.after` | context appended to the call's output |
| PostToolUseFailure | `execute.after` with status not completed, or a shell exit not 0 | not wired | as PostToolUse |
| Stop | not offered by 2.x hooks | `event` session.idle | nothing; a `block` is logged and held as context |
| SubagentStop | not offered | `event` session.idle of a child session | nothing |
| PreCompact | `session.hook("compaction")` (argument not seen yet) | `experimental.session.compacting` | compaction context |
| SessionEnd | not offered | `event` session.deleted | nothing |

On 2.x the injection point is `session.hook("context")`, called before every model step with the system prompt as a
list; context held for a session is added there once. PermissionDenied is not wired: opencode's permission reply
carries no tool call, and chatlog prints nothing for it.

## Tool names
chatlog's hook notes, gates and situation signatures match Claude Code's tool names (`Bash`, `Read`, ...) and the Claude
input keys (`command`, `file_path`). One table in `src/translate.ts` maps opencode's names; argument keys go from
camelCase to snake_case (`filePath` -> `file_path`, `oldString` -> `old_string`), and a file tool's `path` becomes
`file_path`.

| opencode | chatlog sees |
|---|---|
| shell (2.x), bash (1.x) | Bash |
| read | Read |
| write | Write |
| edit | Edit |
| multiedit | MultiEdit |
| glob | Glob |
| grep | Grep |
| list | LS |
| webfetch | WebFetch |
| websearch | WebSearch |
| task | Agent |
| todowrite | TodoWrite |
| todoread | TodoRead |
| patch | Edit |
| any other (an MCP tool, a plugin's tool) | its own name unchanged |

## The answer, applied
`chatlog hook` prints nothing or one JSON object in Claude Code's hook output shape (`hook.Run` writes nothing else).
The plugin takes only that: anything else on stdout (plain text, a truncated `{...`, an array, an error line printed
with exit 0) is not injected and logs one line.
| answer | applied as |
|---|---|
| empty | nothing changes |
| not one JSON object | nothing changes; one log line |
| `hookSpecificOutput.additionalContext` | context |
| `hookSpecificOutput.permissionDecision: deny` + reason | PreToolUse: throw Error(reason); other events: the reason as context |
| `decision: block` + reason | PreToolUse: throw Error(reason); other events: the reason as context (cannot block) |
| `systemMessage` | one log line (a message for the person; a plugin has no channel to the user) |

Where context goes is in the event map. A PreToolUse context is held and appended to that call's output when it ends.
A hook that can change nothing (2.x prompt, any 1.x event) holds its context for the session's next injection point.

## Limits
- No refusal without a transcript. chatlog judges a call (gates, `hook/on/pretool` deny notes) only when it can read
  the turn from the session's Claude transcript; with `transcript_path` empty they pass without a word. In opencode a
  deny note or gate therefore never fires today, though the plugin carries any refusal chatlog prints. Closing this
  needs chatlog to read the turn from its own event rows, or the plugin to write a Claude-shaped turn file under the
  server's sources: a decision for chatlog, not for this plugin.
- No transcript ingest: opencode keeps its history in its own SQLite store, not in a Claude JSONL file. chatlog skips
  the ingest for an empty `transcript_path` without an error: the events and tool calls are recorded, the exchanges'
  text is not in the history yet (see Deferred).
- Stop cannot be blocked: 2.x offers no idle hook to a plugin; on 1.x `session.idle` is an event after the turn ended.
  A Stop gate's block is logged and held as context, not enforced.
- PreCompact cannot be blocked (`hooks.compact` clear does nothing here); context only.
- `systemMessage` reaches the plugin's log only.
- Held context waits for its injection point: a 2.x session that never runs another model step, or a tool call whose
  after hook never fires (aborted, or another plugin threw in before), keeps its held text until the cap evicts it.
  2.x has no session delete hook, so 2.x entries leave only by the cap.
- A 2.x restart, or a second load of the plugin, starts with no sessions seen: the next hook of an old session sends
  SessionStart again (`source: startup`; opencode does not tell a plugin that a session is resumed).
- The 1.x prompt path is not run live: the text part added to `chat.message` carries the ids a 1.x part has, from the
  1.19.4 types, but no 1.x binary was run. When no part id, session id or message id can be read from the hook, the
  text is held for the session's next system prompt instead of being added as a part.

## Install (by hand, for now)
opencode 2.x: in `~/.config/opencode/opencode.jsonc` (or a project's `opencode.json`):
`"plugin": ["file:///abs/path/to/packaging/opencode-plugin"]` (the directory, not a file). opencode 1.x:
`"plugin": ["file:///abs/path/to/packaging/opencode-plugin/src/v1.ts"]`. To run without it, take the line out.

## Tests
`cd packaging/opencode-plugin && node --test test/*.test.ts` on a Node with TypeScript support (official 22.18+
builds; a distro build without it refuses .ts), or with the Bun inside opencode: `BUN_BE_BUN=1 opencode test test/`. No install, no
network, no opencode session, no chatlog: every `testdata/<folder>/<case>.in.json` goes through its pure function and must
equal `<case>.out.json` (testdata/README.md); the shell parts (state, start order, the runner, the log) are tested with
fakes in place of the process, the timers and opencode's hooks.

## Deferred
- Reading opencode's own store (`~/.local/share/opencode/opencode.db`) into the history, as Hermes's state.db is read.
- `chatlog install --opencode` (copy or point at the plugin, add it to opencode.jsonc).
- Speaking HTTP to the socket from the plugin instead of one `chatlog hook` process per event; only if the measured
  per-event cost asks for it.
- PermissionDenied from opencode's permission events; Stop, SubagentStop and SessionEnd on 2.x once it offers them.
