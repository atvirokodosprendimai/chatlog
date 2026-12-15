# chatlog mcp as a Claude Code channel
Up: index.md

A session started with `claude --dangerously-load-development-channels server:chatlog` starts a turn by itself when
another session or agent pushes to a queue it listens to (done, blocked, a request): no waiter script, no poll.

## The pipe
`kv_queue push` (MCP, `POST /kv/queue`, `chatlog q push`) -> the server's one writer commits the item -> FileNotifier appends
one line `{project, prefix, seq, key, item, at}` to `<data-dir>/queue-events.jsonl` -> every `chatlog mcp` (one per session)
follows that file -> `channel.Translate` (pure) -> `notifications/claude/channel` on its stdout -> Claude Code shows
`<channel source="chatlog" prefix=.. seq=.. key=.. project=..>prefix seq item</channel>` and, when idle, starts a turn.

## The contract (Claude Code channels reference)
- At initialize the server declares `capabilities.experimental["claude/channel"] = {}` (only with the channel on).
- An event is `notifications/claude/channel` with `params.content` (the tag's body) and `params.meta` (each entry an attribute;
  keys letters, digits and underscores only). Claude Code acknowledges nothing; events that arrive while it is busy are
  delivered together at the next turn. Channels work in interactive sessions only; under `claude -p` the flag is ignored.
- No instructions line: the MCP instructions (the mcp-instructions text) are kept under the 1500-character cap; the tag's attributes carry the meaning.

## What is sent (internal/channel/channel.go, table test channel_test.go)
- The line's prefix is under one of the channel prefixes: `--channel-prefixes` / `CHATLOG_CHANNEL_PREFIXES` when given,
  else the `channel` role (docs/system.md; default none: no queue push is sent until a user names them). `team/` takes
  `team` and `team/x`, never `teamx`. And the line is this session's: its project is one of the session's names (the key
  the server resolves it to via `GET /project`, and the name it was given), or the prefix starts `global/`, or the
  project is `global`.
- content = `<prefix> <seq> <item>` on one line (the key when an older line has no item); meta = prefix, seq, key, project.
- A push's event names the project by its key: the `/kv/queue` handler resolves the name before the op (an agent may run
  with an alias in CHATLOG_PROJECT, the main session by its root commit: one project, two spellings).
- An agent's push goes to its coordinator only (internal/channel/domain/deliver.go, table test deliver_test.go): for a
  line under `agent/<name>` that passed the checks above, the server reads the note `fleet/coord/<name>` in the event's
  project (the starting session's id, written when the agent starts; only the project's own row, never a global one).
  The line is sent when the note is absent or empty, when the server does not know its own session, when the note equals
  it (case-insensitive), or, on a mismatch, when the coordinator session began with SessionStart source `clear` or
  `compact` (read through `GET /session/born?session=X`, the source of its earliest SessionStart row; a read error, an
  older server's 404 too, counts as such and is logged once). Otherwise it is skipped. Why the last case: the server
  learns its own id once, from the env `CLAUDE_CODE_SESSION_ID` Claude Code gives each MCP child, and a /clear or a
  compaction gives the session a new id the server does not see; such a coordinator may be this session, so it is sent
  (never lost; other sessions of the project may get those pushes too, as before).

## The loop (internal/channel/emit.go, follow.go, watch_linux.go)
- Order: make the inotify watcher, take the file's length (start: nothing pushed before the session is sent), wait for the
  client's `notifications/initialized`, ask the server for this project's key (again at each turn until it answers, logged
  once), then read the finished lines, translate, send, and wait on the watcher.
- The watcher is inotify on the data dir with a non-blocking fd parked in the Go runtime poller: no thread, no poll; only
  records naming the file wake it (an overflow or a cut record too). Its context ends it; a Wait ends with its own context
  by a read deadline at a fixed past instant.
- Ports: File (OSFile / memFile), Watcher (inotify / a channel), Send (mcp-go / a channel); Translate is pure.

## Knowledge lines (internal/knowpush)
A new piece of global knowledge reaches every live session, not only the next wake (above all a solution).
- pipe: kv_write / kv_link (server, the one writer) -> the store says in the write's own transaction which set keys changed
  (`KVWriteOut`: no live row, or another value) and which added links are new (`KVLinkOut`) -> `knowpush.Collect` reads
  their edges and heads once -> `Classify` (pure) -> one line per note on the same `queue-events.jsonl` ->
  `channel.Translate` in each `chatlog mcp` (and the prompt hook, docs/hooks.md) -> one channel event.
- Which shelves are knowledge is the memory's say (roles, docs/system.md): knowledge = a GLOBAL note under a prefix of the
  `knowledge` role; when that prefix is also one of `knowledge_solved`, only with a `solved_by` (or `fixed_by`) edge out;
  or any other note a `solved_by` edge points at (kind `solution`). With no role notes no shelf is knowledge and only
  solutions are sent. A project's note never; a note rewritten with the value it holds never (no second event); a link
  added again never. A counter note never: a key `<note key>/sightings` (raised by `kv_write inc` each time a note is
  seen again, e.g. `memo/x/sightings`) is skipped first whatever its shelf, as is a `solved_by` to or from one
  (`knowpush.Counter`).
- A note under the `tools` role's prefix is never knowledge, even when the knowledge list holds that prefix: neither when
  its value changes nor when a `solved_by` points at it. Why: tool notes are written for the tools one session works
  on, and pushing each change to every session made them noise in all the others; a session that calls a tool already
  gets its note at that moment, from the pretool hook. The problem a `solved_by` names is still sent, so the solution
  reaches every session through that line, and `kv_read keys [<tool key>]` reads the tool note.
  PROMISE: no knowledge line has a key under the tools prefix (`knowpush.Classify` skips it first, after the counter
  check: one place decides). DEFERRED: a session that does not call the tool hears of its change only at the next wake.
- When: a write that changes the value of such a note; a NEW `solved_by` from a global note sends the problem (when it
  sits under a `knowledge_solved` prefix) and, when it is a global note and not a tool note, its solution. A note under a
  `knowledge_solved` prefix written first and linked after is sent at the link.
- The line (made-up shelves `memo/`, scope `zone/`): `{"project":"global","prefix":"knowledge","key":"memo/x",
  "item":"knowledge: memo/x - <head>","kind":"memo","islands":["garden"],"at":...}`; the head's first line, at most 300
  bytes; the scopes travel in the field kvq names `islands`. An older `chatlog mcp` skips it (its prefix list does not
  hold `knowledge`).
- The event: content `knowledge: <key> - <head>`, meta `key` and `kind` (the knowledge prefix without its `/`, or
  `solution`). Read the note with `kv_read keys [<key>]`.
- Debounce (internal/channel/debounce.go; a batch writer once made ~150 wakes in 4 minutes):
  the first knowledge piece of a quiet session goes at once in the form above and opens a window (default 30s); the
  pieces that come in it are held and go as ONE event at its end: `knowledge: N new/changed notes: k1 k2 ... (+M more)`,
  meta `kind=batch`, `count=N`, ten keys named in the order they came, no heads (read them with `kv_read keys`). A held
  batch of one piece goes in the single form with its newest head. A key counts once per window (the opener's key
  written again inside its window is not announced again). A steady stream is at most two events per window (opener,
  batch); the batch never comes before its opener. Queue pushes are never held. What is held when the loop returns
  normally is sent then, and a batch its timer is sending is waited for; a killed process loses what it held.
  Send is called from the loop and from a window's timer (the real one only queues).
  Time is the `Clock` port (clock.go); the tests run on a fake clock (debounce_test.go).
- Scopes: with the `scope` role set (say `zone/`), a note linked by the `scope_edge` word (default `applies_to`) to a
  scope node `zone/<name>` (or `global/zone/<name>`) is that scope's: it goes only to sessions whose project's wake
  follows the node, i.e. a follow line (`global/<wake>follow/<n>` or the project's `<wake>follow/<n>`, `PREFIX DEPTH`,
  after the project's `off` keys) whose prefix the node `zone/<name>` starts with (`zone/` follows every scope). Every
  other knowledge line goes to every session. No `scope` role (the default): no note is scoped.
- The follow lines are read once through the server at the start (asked again at each turn until the server answers, like
  the project key; until then no scoped line is sent). A follow line changed mid-session counts from the next session.
- A scope link added after the note was sent does not send it again: the first line went to every session.
- The roles reach the channel as `mcpserver.ChannelIn.Roles` (read once when `chatlog mcp` starts; zero: the defaults).
- Knowledge mode `scoped` (the mode note below): a session takes only the knowledge lines scoped to its OWN node, a follow
  line of its project's own wake list (never the global layer's) that is exactly `zone/<name>` (`global/` and a trailing `/`
  are the same). An unscoped line, another node's line and a line of a node only the global layer follows are skipped; a
  follow line of the whole scope (`zone/`) or of a path below the node is not the node. The rest reaches it through its wake.

## Knobs
- `chatlog mcp --channel off` or `CHATLOG_CHANNEL=off` (also 0, false, no): off (no capability, no watcher). Default on.
  Another word is off with one stderr line: a word the server cannot read never stops the MCP server and its tools.
- `--channel-knowledge off` or `CHATLOG_CHANNEL_KNOWLEDGE=off` (same words, same rule for another word): no knowledge lines.
  Default on. `--channel off` turns them off too.
- The knowledge window: the global note `global/<hooks>channel/knowledge/window` (`<hooks>` the `hooks` role's prefix;
  `channel.KnowledgeWindowNote(roles)`), its first word a Go duration (`45s`, `2m`;
  the rest may say why). Read through the server at the start and at each turn until it answers, like the follow lines;
  counts from the next window. No note: 30s. A bad value (not a duration, or under the 1s minimum): 30s and one stderr
  line (not clamped to 1s).
  A note, not a flag: one write changes every session's window, no MCP config edited per session.
- The knowledge mode: the note `<hooks>channel/knowledge/mode` (`channel.KnowledgeModeNote(roles)`), its first word `all`
  or `scoped` in any case (the rest may say why). Read for the session's project: its own note, else the note of a project
  it uses, else the global `global/<hooks>channel/knowledge/mode`; at the start and at each turn until the server
  answers, then kept for the session. No note: `all` (every unscoped line and a followed scope's, as above). Another
  word: `all` and one stderr line, never a stop. Queue pushes are never affected by the mode.
- `--channel-prefixes` / `CHATLOG_CHANNEL_PREFIXES` (comma separated): overrides the `channel` role.
- Not Linux: no inotify here, the channel is off and the server says so once on stderr; never a poll in its place.

## Known limits
- In scoped mode a shared node the project's own wake follows by an exact line (a node every scope's project follows) counts
  as the own node too: follow such a node by another line form, or leave the project in mode `all`.
- mcp-go queues 100 notifications for its stdout writer and drops past that, silently: a burst that large is read from the
  queue itself (kv_queue read) anyway.
- Pushes made while no session runs are not replayed; a session's wake reads the queues (kv_queue read with its cursor).
- A file replaced by a longer one is read from the old offset (nothing rotates it today; a shorter one is read from 0).
  A read error waits for the next push to be retried. A line past 1 MiB without a newline is dropped and logged.
- Every write in the data dir (the sqlite WAL) wakes the inotify read once; only a record naming the file costs a stat.
- An item is shown to the model as written: anyone who can push to this user's server (the same user's processes) can put
  a line in front of the session; the same holds for every kv note it reads.

## How it was proven (2026-12-06)
- Tests: channel (Translate table, kvq round trip, Follower, Run with fakes, real inotify), mcpserver (the stdio server over
  pipes: initialize declares the capability, a push after initialized comes out as one notification; off declares nothing).
- Real binaries: `chatlog server` + `chatlog project alias KEY proj` + `chatlog mcp` (CHATLOG_PROJECT=KEY) +
  `chatlog q push --project proj|other ...`: the alias push came out by key, another project's did not, a global one did.
