# hookon in words (written before the code)

The contract is docs/hooks.md, "Hook notes: hook/on/<event>/<name>"; this file says each branch of the code in plain words.

## Parse (notes in, notes on and bad keys out)

- Look only at keys that start with `hook/on/` (the read already merged a project's own over `global/`, keys come bare).
- Split the rest on `/`: exactly 2 parts is an on note `<event>/<name>`, exactly 3 is a parameter `<event>/<name>/<param>`;
  any other count is bad.
- `<event>` must be one of prompt, pretool, posttool, stop, substop, else the key is bad.
- `<name>` must match `^[a-z0-9-]{1,32}$`, else bad.
- An on note's value, trimmed and lower-cased: `on` turns the note on, `off` off; anything else is bad and the note is off.
- A parameter name not in {tool, in, out, err, key, counter, count, action} is bad and keeps its note off (whether or not
  the note is on). A parameter the event does not have is the same: `tool` only on pretool/posttool, `out` and `err` only
  on posttool, `key=tool` only on pretool/posttool, `deny` only on pretool.
- Values are checked only for notes that are on (an off note's patterns are not compiled):
  - `tool`: compiled as the gates' tool form (whole name); a compile error is bad.
  - `in`, `out`: the gates' input form (case-insensitive, per line); a compile error is bad.
  - `err`: yes, no or any (any = no condition), else bad.
  - `key`: input (default), tool or none, else bad.
  - `counter`: the name shape `^[a-z0-9-]{1,32}$`, else bad; default the note's own name.
  - `count`: a base-10 integer from 1 to 1000000000, else bad; absent = no threshold (0).
  - `action`: the first word is say, deny, inc, dec or reset. say and deny need a TEXT (the rest, trimmed, not empty).
    inc, dec and reset take at most one more word, a kv KEY. Anything else is bad. A note on with no action is bad
    (the `/action` key is named): it could do nothing.
  - `count` on inc, dec or reset is bad: the count is read after the one write, so a moving note cannot be conditioned
    on it without a second read (the contract's order: moves first, then the counts of say and deny).
- A note with any bad key stays off; the bad keys are returned sorted, each once. The notes on are returned sorted by
  event, then name.

## Match (one event in: which notes hit, the counter keys, the moves)

- A note hits when its event is the event given AND
  - its `tool` is nil or matches the tool name (tool events only),
  - its `in` is nil or matches the text: the tool's text (Bash: the command; else the input JSON compacted) for
    pretool/posttool, the prompt for prompt/stop/substop,
  - posttool only: `err` yes needs Failed true, `err` no needs Failed false; `out` nil or matching the result text.
- A pretool deny note does not hit a call that only turns hook/on notes off or deletes them (gate.Loosens with the
  prefix `hook/on/` and 2 segments): never locked out.
- The key text: `input` the text above with every whitespace run made one space and trimmed; `tool` the tool name;
  `none` the empty text. Its hash: the first 16 hex of sha256 of the key text.
- The counter key: `counter/hook/<counter>/<session>/<hash>`, only when the session matches `^[A-Za-z0-9-]{1,64}$`;
  else there is none. A moving note with an explicit KEY moves that KEY (session or not).
- A hit that needs its own counter (a count threshold, or a move without KEY) and has none is dropped: it passes.
- Moves: inc adds 1, dec subtracts 1 to the key; deltas on one key add up; a key whose deltas sum to 0 is left out.
  Resets: each reset key once. A key both reset and moved: the reset wins, the move is left out (one write cannot
  hold both; a reset means start again).
- Keys: every hit's key (counter or explicit), each once, sorted, to read the counts after the write.
- Hits are returned sorted by name.

## Act (hits and counts after the moves in: context, deny, the rows)

- For each hit in name order: count = Counts[key] (0 when absent).
- A hit with a threshold N acts only when count >= N.
- say: the TEXT with `{count}` and `{key}` (key text cut to 200 bytes) replaced; the texts are joined with a newline.
- deny: only while no deny is chosen yet. It passes (does not act) when the turn was not read (HasTurn false: like the
  gates, no turn no judgement), or when a recall tool (the act gate's default recall pattern) or a scout agent ran in
  the turn after the last same-key call of the turn; with no same-key call in the turn, any recall in the turn passes.
  A same-key call is a call of the turn, not this one (its id is not ToolUseID), that the note's tool and in match and
  whose key text equals the hit's. Else Deny = `chatlog hook/on/<event>/<name>: TEXT` expanded.
- inc, dec, reset: they acted in the write; each is a row with the count read after it.
- Every hit that acts is one Fired: event, name, action word, hash, count.

## PermissionDenied (event word `denied`, written before the code, 2026-12-10)

What the installed binary says (Claude Code 2.1.309, `strings ~/.local/share/claude/versions/2.1.309`, searched in a file):
- The input, built in one function: `hook_event_name:"PermissionDenied",tool_name:e,tool_input:r,tool_use_id:n,reason:s,...lne(e,h)`,
  where `lne` adds `{mcp_server:...}` only for an MCP tool. The help text: `PermissionDenied:{summary:"After auto mode
  classifier denies a tool call",description:"Input to command is JSON with tool_name, tool_input, tool_use_id, and reason.`
  The classifier's prompt: `The reason MUST begin with the exact name of the matching BLOCK rule in square brackets (e.g.
  [Irreversible Local Destruction])`.
- The output schema: `u({hookEventName:A("PermissionDenied"),retry:O().optional()})`, and the reader keeps only
  `case"PermissionDenied":K.retry=e.hookSpecificOutput.retry`; every neighbour (PostToolUseFailure, Stop, ...) has
  `additionalContext:o().optional()`, this one has not. So additionalContext: NO. Nothing a hook prints at this event
  reaches the model, except `retry:true` (`Return {"hookSpecificOutput":{"hookEventName":"PermissionDenied","retry":true}}
  to tell the model it may retry.`).
- The matcher is the tool name (`case"PermissionDenied":return e.tool_name`), as PreToolUse's: install it with `*`.

The hook (internal/hook):
- `chatlog hook PermissionDenied` closes the call's tools row (by `tool_use_id`, the one PreToolUse opened) with
  `[denied: <reason>]` (redacted and cut as any field; a call that touches a dotenv file keeps `[denied: ` + the dotenv
  marker + `]`, never the reason's text); with no open row it writes the call's own row with that output, as
  PostToolUseFailure does. Pieces off `tools`: no row. It pushes no transcript (a tool event).
- A shape it does not know (no `tool_use_id`, or no `reason`): the row is still closed or written with what is there
  (`[denied]` without a reason), the missing field is logged, and the call passes.
- It prints nothing, ever: no retry (the classifier's refusal stands), no context (the event takes none).

The notes (internal/hookon), event word `denied`:
- Parameters: `tool` (a tool event), `in` (over the tool text, as pretool's), `out` (over the reason), `key` (input, tool
  or none), `counter`, `count`, `action`; and what any event takes from the other parts (`window`, a reading action such
  as `rag`). `err` is posttool's only: bad here.
- Actions: say, inc, dec, reset. deny is pretool's only (the call is already denied): bad here.
- A `say` (and any reading action's text) cannot be injected at this event (no additionalContext, above). It is kept as
  an owed text: a `HookOnSay` row of the session holding the text (a second owed text before it is printed is joined
  under the first, newline between). The session's next UserPromptSubmit, PreToolUse, PostToolUse or PostToolUseFailure
  that reads the hook notes and finds a `denied` note on prints it once, before that event's own note texts, and clears
  it with an empty `HookOnSay` row (the Check row's way). Stop and SubagentStop do not print it (a Stop's context makes
  the turn go on). A session id that is empty keeps no owed text.
- Two hooks of one session at once (parallel tool calls; review 2026-12-10): the append (read the owed text, write it
  with the new one under it) and the take (read it, write the empty row) are each ONE write transaction of the store
  (store.AppendInput, store.TakeInput), so two denials at once lose neither text and of two hooks at once only one
  prints it.
- The cap: each text is redacted and cut to `hooks.max_field_bytes` alone; when the joined text passes the cap the
  OLDEST texts go, whole lines first, so the newest denial's text is the one kept.
- With no `denied` note on, no event reads the owed row: no extra read, every answer byte for byte as before.

Known limits (decided here): an owed text waits while no `denied` note is on and is printed when one is turned on again;
a subagent's denial shares the session's owed row, so the next hook of the session (the subagent's or the main
thread's) prints it; a PreToolUse a gate refused does not print it (it waits for the next).
