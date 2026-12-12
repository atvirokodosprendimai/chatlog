# chatlog mcp as a Claude Code channel (2026-12-06)
Up: index.md

A session started with `claude --dangerously-load-development-channels server:chatlog` starts a turn by itself when a
fleet agent pushes `agent/<name>` (done, blocked) or someone pushes a `global/core/` request: no waiter script, no poll.

## The pipe
`kv_queue push` (MCP, `POST /kv/queue`, `chatlog q push`) -> the server's one writer commits the item -> FileNotifier appends
one line `{project, prefix, seq, key, item, at}` to `<data-dir>/queue-events.jsonl` -> every `chatlog mcp` (one per session)
follows that file -> `channel.Translate` (pure) -> `notifications/claude/channel` on its stdout -> Claude Code shows
`<channel source="chatlog" prefix=.. seq=.. key=.. project=..>prefix seq item</channel>` and, when idle, starts a turn.

## The contract (Claude Code channels reference, read 2026-12-06)
- At initialize the server declares `capabilities.experimental["claude/channel"] = {}` (only with the channel on).
- An event is `notifications/claude/channel` with `params.content` (the tag's body) and `params.meta` (each entry an attribute;
  keys letters, digits and underscores only). Claude Code acknowledges nothing; events that arrive while it is busy are
  delivered together at the next turn. Channels work in interactive sessions only; under `claude -p` the flag is ignored.
- No instructions line: `mcpserver.Core` is at 1497 of the 1500-character cap; the tag's attributes carry the meaning.

## What is sent (internal/channel/channel.go, table test channel_test.go)
- The line's prefix is under one of `--channel-prefixes` (default `agent/,global/core/`; `agent/` takes `agent` and `agent/x`,
  never `agentx`), and the line is this session's: its project is one of the session's names (the key the server resolves
  it to via `GET /project`, and the name it was given), or the prefix starts `global/`, or the project is `global`.
- content = `<prefix> <seq> <item>` on one line (the key when an older line has no item); meta = prefix, seq, key, project.
- A push's event names the project by its key since this branch: the `/kv/queue` handler resolves the name before the op
  (fleet agents run with an alias in CHATLOG_PROJECT, the main session by its root commit: one project, two spellings).

## The loop (internal/channel/emit.go, follow.go, watch_linux.go)
- Order: make the inotify watcher, take the file's length (start: nothing pushed before the session is sent), wait for the
  client's `notifications/initialized`, ask the server for this project's key (again at each turn until it answers, logged
  once), then read the finished lines, translate, send, and wait on the watcher.
- The watcher is inotify on the data dir with a non-blocking fd parked in the Go runtime poller: no thread, no poll; only
  records naming the file wake it (an overflow or a cut record too). Its context ends it; a Wait ends with its own context
  by a read deadline at a fixed past instant.
- Ports: File (OSFile / memFile), Watcher (inotify / a channel), Send (mcp-go / a channel); Translate is pure.

## Knowledge lines (internal/knowpush, task/kpush, 2026-12-07)
A new piece of global knowledge reaches every live session, not only the next wake (above all a solution).
- pipe: kv_write / kv_link (server, the one writer) -> the store says in the write's own transaction which set keys changed
  (`KVWriteOut`: no live row, or another value) and which added links are new (`KVLinkOut`) -> `knowpush.Collect` reads
  their edges and heads once -> `Classify` (pure) -> one line per note on the same `queue-events.jsonl` ->
  `channel.Translate` in each `chatlog mcp` (and the prompt hook, docs/hooks.md) -> one channel event.
- Knowledge = a GLOBAL note that is `rule/*` or `lesson/*`; `known/*` or `fact/*` with a `solved_by` (or `fixed_by`) edge
  out; or any other note a `solved_by` edge points at (kind `solution`). A project's note never; a note rewritten
  with the value it holds never (no second event); a link added again never. A counter note never: a key
  `<note key>/sightings` (raised by `kv_write inc` each time a note is seen again, e.g. `lesson/x/sightings`) is skipped
  first whatever its shelf, as is a `solved_by` to or from one (`knowpush.Counter`, task/kpsight).
- A `tool/*` note is never knowledge (task/notool, 2026-12-13; it was kind `tool` from task/chatpush65): neither when its
  value changes nor when a `solved_by` points at it. Why: tool notes are written for the tools one session works on, and
  pushing each change to every session made them noise in all the others; a session that calls a tool already gets its
  note at that moment, from the pretool rag hook note. The problem a `solved_by` names (a `known/` or `fact/`) is still
  sent, so the solution reaches every session through that line, and `kv_read keys [<tool key>]` reads the tool note.
  PROMISE: no knowledge line has a key under `tool/` (`knowpush.Classify` skips it first, after the counter check: one
  place decides). DEFERRED: a session that does not call the tool hears of its change only at the next wake; the kind
  `tool` is gone from the line, an older reader never needed it.
- When: a write that changes the value of such a note; a NEW `solved_by` from a global note sends the problem and, when it
  is a global note and not a `tool/` one, its solution. A `known/` written first and linked after is sent at the link.
- The line: `{"project":"global","prefix":"knowledge","key":"rule/x","item":"knowledge: rule/x - <head>","kind":"rule",
  "islands":["webshop"],"at":...}`; the head's first line, at most 300 bytes. An older `chatlog mcp` skips it (its
  prefix list does not hold `knowledge`).
- The event: content `knowledge: <key> - <head>`, meta `key` and `kind` (rule, lesson, known, fact or solution).
  Read the note with `kv_read keys [<key>]`.
- Debounce (internal/channel/debounce.go, task/tunnel-G 2026-12-10; a batch writer once made ~150 wakes in 4 minutes):
  the first knowledge piece of a quiet session goes at once in the form above and opens a window (default 30s); the
  pieces that come in it are held and go as ONE event at its end: `knowledge: N new/changed notes: k1 k2 ... (+M more)`,
  meta `kind=batch`, `count=N`, ten keys named in the order they came, no heads (read them with `kv_read keys`). A held
  batch of one piece goes in the single form with its newest head. A key counts once per window (the opener's key
  written again inside its window is not announced again). A steady stream is at most two events per window (opener,
  batch); the batch never comes before its opener. Queue pushes are never held. What is held when the loop returns
  normally is sent then, and a batch its timer is sending is waited for; a killed process loses what it held.
  Send is called from the loop and from a window's timer (the real one only queues).
  Time is the `Clock` port (clock.go); the tests run on a fake clock (debounce_test.go).
- Islands: a note with `applies_to island/<name>` (or `global/island/<name>`, `island/common`) is that island's: it goes
  only to sessions whose project's wake follows the node, i.e. a follow line (`global/wake/follow/<n>` or the project's
  `wake/follow/<n>`, `PREFIX DEPTH`, after the project's `off` keys) whose prefix the node `island/<name>` starts with
  (`island/` follows every island). Every other knowledge line goes to every session.
- The follow lines are read once through the server at the start (asked again at each turn until the server answers, like
  the project key; until then no island's line is sent). A follow line changed mid-session counts from the next session.
- An island link added after the note was sent does not send it again: the first line went to every session.

## Knobs
- `chatlog mcp --channel off` or `CHATLOG_CHANNEL=off` (also 0, false, no): off (no capability, no watcher). Default on.
  Another word is off with one stderr line: a word the server cannot read never stops the MCP server and its tools.
- `--channel-knowledge off` or `CHATLOG_CHANNEL_KNOWLEDGE=off` (same words, same rule for another word): no knowledge lines.
  Default on. `--channel off` turns them off too.
- The knowledge window: the global note `global/hook/channel/knowledge/window`, its first word a Go duration (`45s`, `2m`;
  the rest may say why). Read through the server at the start and at each turn until it answers, like the follow lines;
  counts from the next window. No note: 30s. A bad value (not a duration, or under the 1s minimum): 30s and one stderr
  line (not clamped to 1s).
  A note, not a flag: one write changes every session's window, no MCP config edited per session.
- `--channel-prefixes` / `CHATLOG_CHANNEL_PREFIXES` (comma separated).
- Not Linux: no inotify here, the channel is off and the server says so once on stderr; never a poll in its place.

## Known limits
- mcp-go queues 100 notifications for its stdout writer and drops past that, silently: a burst that large is read from the
  queue itself (kv_queue read) anyway.
- Pushes made while no session runs are not replayed; a session's wake reads the queues (kv_queue read with its cursor).
- A file replaced by a longer one is read from the old offset (nothing rotates it today; a shorter one is read from 0).
  A read error waits for the next push to be retried. A line past 1 MiB without a newline is dropped and logged.
- Every write in the data dir (the sqlite WAL) wakes the inotify read once; only a record naming the file costs a stat.
- An item is shown to the model as written: anyone who can push to this user's server (the same user's processes) can put
  a line in front of the session; the same holds for every kv note it reads.

## How it was proven (2026-12-06, host-1)
- Tests: channel (Translate table, kvq round trip, Follower, Run with fakes, real inotify), mcpserver (the stdio server over
  pipes: initialize declares the capability, a push after initialized comes out as one notification; off declares nothing).
- Real binaries: `chatlog server` + `chatlog project alias KEY teis` + `chatlog mcp` (CHATLOG_PROJECT=KEY) +
  `chatlog q push --project teis|other ...`: the alias push came out by key, another project's did not, a global one did.
