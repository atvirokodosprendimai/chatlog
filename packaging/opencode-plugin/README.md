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

## Promise
Once the plugin is loaded (and `chatlog` is on PATH, or `CHATLOG_BIN` names it):
1. Every opencode session start, prompt, tool call (before and after), failed tool call, compaction, idle and session
   delete is recorded in chatlog's store, under the project of the session's directory, as the Claude Code events below.
2. What chatlog answers reaches the model: the prompt's context as an added text part of the user message, a tool
   call's context appended to the tool output, compaction context into the compaction prompt.
3. A `PreToolUse` refusal (a gate, or a hook note with `deny`) stops the opencode tool call: the plugin throws an
   Error with the refusal's reason, which opencode shows to the model as the call's error.
4. The plugin never breaks a session: no `chatlog` binary, a non-zero exit, output that is not chatlog's, or a call
   past its bound (`CHATLOG_OPENCODE_TIMEOUT_MS`, default 5000) leaves the opencode call unchanged and writes one line
   to opencode's log.

## Event map
| chatlog event (Claude Code name) | opencode hook | what is sent | what the answer may change |
|---|---|---|---|
| SessionStart | `event` session.created (no parentID) | session id, directory, source `startup` | system prompt of the session's next turn (`experimental.chat.system.transform`) |
| UserPromptSubmit | `chat.message` | the text parts of the user message as `prompt` | an added text part in `output.parts` |
| PreToolUse | `tool.execute.before` | tool name (table below), args (keys in snake_case), callID as tool_use_id | deny: throw Error(reason); context: kept for the call's output |
| PostToolUse | `tool.execute.after` | tool, args, output as tool_response | context appended to `output.output` |
| PostToolUseFailure | `event` session.next.tool.failed | callID, tool and args remembered from the before hook, the error text | nothing (an event cannot change a call); context is kept for the next prompt |
| Stop | `event` session.idle | session id | nothing; a `block` cannot stop opencode (see limits) |
| SubagentStop | `event` session.idle of a session with parentID | session id | nothing |
| PreCompact | `experimental.session.compacting` | trigger `auto` | context appended to `output.context` |
| SessionEnd | `event` session.deleted | reason `deleted` | nothing |

PermissionDenied is not wired: opencode's permission reply carries no tool call, and chatlog prints nothing for it.

## Tool names
chatlog's hook notes, gates and sit/ signatures match Claude Code's tool names (`Bash`, `Read`, ...) and the Claude
input keys (`command`, `file_path`). One table in `src/translate.ts` maps opencode's names; argument keys go from
camelCase to snake_case (`filePath` -> `file_path`, `oldString` -> `old_string`).

| opencode | chatlog sees |
|---|---|
| bash | Bash |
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
`chatlog hook` prints nothing, plain text, or one JSON object in Claude Code's hook output shape:
| answer | applied as |
|---|---|
| empty | nothing changes |
| plain text | context (as below) |
| `hookSpecificOutput.additionalContext` | context |
| `hookSpecificOutput.permissionDecision: deny` + reason | PreToolUse: throw Error(reason); other events: the reason as context |
| `decision: block` + reason | PreToolUse: throw Error(reason); other events: the reason as context (cannot block) |
| `systemMessage` | one line in opencode's log (a message for the person; a plugin has no channel to the user) |

Context goes where the event lets it: UserPromptSubmit a text part, PostToolUse the tool output, PreCompact the
compaction context, SessionStart the next system prompt. A PreToolUse context is held and appended to that call's
output when it ends. An event that can change nothing (Stop, failure, idle, delete) holds its context for the
session's next prompt.

## Limits (what opencode does not let a plugin do)
- Stop cannot be blocked: `session.idle` is an event after the turn ended. A Stop gate's block is shown at the next
  prompt as context, not enforced.
- PreCompact cannot be blocked (`hooks.compact` clear does nothing here); context only.
- No transcript: opencode keeps its history in its own SQLite store, not in a Claude JSONL file. `transcript_path` is
  sent empty, and chatlog then skips the transcript ingest without an error: the events are recorded, the exchanges'
  text is not in the history yet (see DEFERRED).
- `systemMessage` reaches the log only.

## Install (by hand, for now)
```
mkdir -p ~/.config/opencode/plugins
cp packaging/opencode-plugin/src/*.ts ~/.config/opencode/plugins/chatlog/   # or point opencode.jsonc at the folder
```
and in `~/.config/opencode/opencode.jsonc`: `"plugin": ["file:///path/to/packaging/opencode-plugin/src/index.ts"]`.
`opencode --pure` runs without plugins.

## Tests
`node --test packaging/opencode-plugin/test/` (Node 22.18+ runs the TypeScript directly; no install, no network,
no opencode, no chatlog): every `testdata/in/*.json` goes through translate or apply and must equal its
`testdata/out/*.json`.

## Deferred
- Reading opencode's own store (`~/.local/share/opencode/opencode.db`) into the history, as Hermes's state.db is read.
- `chatlog install --opencode` (copy the plugin, add it to opencode.jsonc).
- Speaking HTTP to the socket from the plugin instead of one `chatlog hook` process per event; only if the measured
  per-event cost asks for it.
- PermissionDenied from opencode's permission events.
