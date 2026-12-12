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
1. Every opencode session start, prompt, tool call (before and after) and failed tool call is recorded in chatlog's
   store, under the project of the session's directory, as the Claude Code events below (on 1.x also idle, compaction
   and session delete).
2. What chatlog answers reaches the model: on 2.x a prompt's and a session start's context goes into the system prompt
   of the next model step, a tool call's context is appended to that call's output; on 1.x as the table says.
3. A `PreToolUse` refusal chatlog prints stops the opencode tool call: the plugin throws an Error with the refusal's
   reason, which opencode shows to the model as the call's error. Today chatlog prints a refusal (a gate, a deny note)
   only when it can read the session's turn from a Claude transcript, which opencode does not have (see limits).
4. The plugin never breaks a session: no `chatlog` binary, a non-zero exit, output that is not chatlog's, or a call
   past its bound (`CHATLOG_OPENCODE_TIMEOUT_MS`, default 5000) leaves the opencode call unchanged and writes one line
   to opencode's log.

## Event map
| chatlog event (Claude Code name) | opencode 2.x | opencode 1.x | what the answer may change |
|---|---|---|---|
| SessionStart | first `prompt` or tool hook of a session id | `event` session.created | context held for the next system prompt |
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
- `systemMessage` reaches opencode's log only.

## Install (by hand, for now)
opencode 2.x: in `~/.config/opencode/opencode.jsonc` (or a project's `opencode.json`):
`"plugin": ["file:///abs/path/to/packaging/opencode-plugin"]` (the directory, not a file). opencode 1.x:
`"plugin": ["file:///abs/path/to/packaging/opencode-plugin/src/v1.ts"]`. `opencode --pure` runs without plugins.

## Tests
`cd packaging/opencode-plugin && node --test test/` on a Node with TypeScript support (official 22.18+ builds; a distro
build without it refuses .ts), or with the Bun inside opencode: `BUN_BE_BUN=1 opencode test test/`. No install, no
network, no opencode session, no chatlog: every `testdata/<folder>/<case>.in.json` goes through its pure function and must
equal `<case>.out.json` (testdata/README.md).

## Deferred
- Reading opencode's own store (`~/.local/share/opencode/opencode.db`) into the history, as Hermes's state.db is read.
- `chatlog install --opencode` (copy or point at the plugin, add it to opencode.jsonc).
- Speaking HTTP to the socket from the plugin instead of one `chatlog hook` process per event; only if the measured
  per-event cost asks for it.
- PermissionDenied from opencode's permission events; Stop, SubagentStop and SessionEnd on 2.x once it offers them.
