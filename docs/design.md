# chatlog design: a few small pipes

Up: index.md

This page explains how chatlog works by one idea: every part is a small pipe that reads from a queue, changes what it
read, and writes to another queue. It is the map; each mechanism has its own page, linked at the end.

## 1. The idea: keep it simple, keep it a pipe

```
READ a queue  ->  T (a pure step)  ->  WRITE a queue
```

- **Everything is a queue.** A file, a socket, a table, a stream of events: a step reads one and writes another. A queue can
  be written out as a file, so what a step gets and what it gives can always be looked at.
- **A step (T) is pure.** One input in, one output out. It does not read the clock, the network or a store by itself, so
  it is tested offline: a fixture file in, the expected file out.
- **The outside is behind a wrapper.** Time, files, sockets, processes and outside programs are reached only through one
  port with a real and a fake side. That is what keeps a T pure, and a test fast and the same on every run.
- **One store, one writer.** Every store has exactly one owner that writes it. Everyone else reads it, or sends the owner
  a command. Two writers to one store is a design bug.
- **A step never eats its own output.** A step does not write back into its own input or call itself. If something must
  go round again (a retry, the next page), a separate step or loop decides that and feeds it.
- **Two parts that do not fit get a translator between them**, `A -> C -> B`, and A and B stay as they are.
- **The shortest pipe wins.** Before adding a part, write the pipe of parts that already exist. A new part is added only
  for what no existing part can do.

## 2. chatlog as four pipes

chatlog is one Go binary. The store is one SQLite file (with FTS5 for words) plus a vector index for meaning. The
**server** (`chatlog server`) is the store's one writer; everything else reaches it over a unix socket.

### Pipe 1: a session event becomes a record

```
Claude Code event (JSON on stdin) -> chatlog hook <Event> -> POST /hook on the socket -> server: hook.Run -> SQLite
                                                       \-> (no server) write SQLite locally, spool.jsonl on a lock
```

- **Read:** one hook event (a prompt, a tool call, a session start or end).
- **Change:** redact secrets by shape, cut long fields, match the event against the rules in the notes (pipe 3).
- **Write:** an `events` row, and the context to inject back into the session (`additionalContext`).
- **Writer:** the server. A hook that finds no server writes the file itself, waits at most 1 s for the lock, and puts a
  row it cannot write into `spool.jsonl` for the next hook. A hook always exits 0: memory must never break a session.

### Pipe 2: a transcript becomes searchable history

```
~/.claude/projects/*.jsonl -> ingest (cursor) -> exchanges (one prompt + everything up to its answer) -> FTS5 + vectors
```

- **Read:** the transcript files, from a saved cursor, so a run reads only what is new and can be repeated safely.
- **Change:** cut the stream into exchanges; redact; embed the text when an embedder is set.
- **Write:** exchange rows, their words index, their vectors.
- **Search** is a read on the same store: words (FTS5) and meaning (vectors) fused by rank, then a reranker over the top.
  A step that did not run is reported as `degraded`, never dropped in silence.

### Pipe 3: a prompt or a tool call meets the notes

```
prompt / tool call -> match against kv notes (situations, checks, gates) -> lines injected before the model acts
```

- **Read:** the event and the notes (`kv`).
- **Change:** a pure match: which notes this event fires.
- **Write:** text into the session (the time, standing lines, situations with their rules), or a refusal from a gate.
- The rules are **data, not code**: chatlog knows only the key shapes (section 3). A new rule is a `kv_write`, no release.

### Pipe 4: a note change reaches live sessions

```
kv_write / kv_link / kv_queue push -> server commits -> queue-events.jsonl -> chatlog mcp (inotify) -> channel notification
```

- **Read:** the events file, from the end the session last saw.
- **Change:** filter by prefix and project; batch a burst into one line.
- **Write:** a notification into every live session that follows those prefixes.
- **Writer:** again the server; `chatlog mcp` only reads the file and forwards.

### The notes (kv) in one paragraph

A note is a key (at most 5 segments, `kind/name`) and one short line, under 200 bytes, that points to where the truth is
(a chat id, `file:line`, a commit). A long text goes into an optional body behind that line. A write never changes an old
row, so the notes can be read as they stood at any time; a delete is soft. Notes relate by typed edges
(`kv_link s -p-> o`: `affects`, `decided_by`, `problem_of`, `solved_by`, `supersedes` and more), and a recall walks those
edges instead of searching everything.

## 3. Rules as data: situations, `sit/<g>`

A **situation** is a plain cause and effect stored as notes: when this happens, show that. Its name is one short key; in
the setup this project grew up in, each name is a single CJK glyph, because a glyph is short, has no spaces, and cannot
be mistaken for an ordinary word. The glyph is only a name; its meaning is the note's value.

| Key | Value | What it does |
|---|---|---|
| `sit/<g>` | `WHAT \| move: ...` | the situation: what happened and what to do |
| `sit/<g>/words/<n>` | a regex over the prompt | a prompt that matches fires the situation |
| `sit/<g>/sig/<n>` | `TOOLRX :: INRX` | a tool call that matches fires it, before the call runs |
| `sit/<g>/on/<n>` | `startup\|compact\|clear` | a session event arms it (the wake) |
| `kv_link rule/<x> applies_to sit/<g>` | | the rule is printed with the situation |

One firing, step by step (the values shortened):

```
tool call "git commit -m ..."  ->  sit/合/sig/1 = "Bash :: \bgit\s+(commit|merge|push)\b" matches
  ->  print sit/合 = "MERGE/PUSH/COMMIT | move: commit always, push when done, record the task as done"
  ->  print every rule linked applies_to sit/合
  ->  write one event row (so a situation that never fires can be found and dropped)
```

The glyphs used in that setup, as an example of what a set of situations can look like:

| Glyph | Situation | Fires on |
|---|---|---|
| 醒 | wake | session start, compaction, `/clear`: load the whole memory before any work |
| 聞 | short reply | a prompt of a few words: say how it was read, then act |
| 道 | design question | words like design, architecture, a new tool: recall first, write the pipe first |
| 合 | commit, merge, push | a git command that changes history |
| 試 | test on a host | `go test`, builds |
| 筆 | edit through the shell | `sed -i`, heredocs into files: use the file tool |
| 記 | write memory | `kv_write`: short values, pointers, links |
| 使 | brief an agent | an agent call: what the brief must carry |
| 診 | debug, performance | words like slow, trace, benchmark: measure, do not guess |
| 禁 | production | a command against a production host: read only, a write needs a person's word |
| 島 | a running system's data | read it through the system's own API, never its files |
| 設 | config, network | compose files, `.env`: read secrets by key names only |
| 移 | export, bulk write | bulk writes go to a new generation, never into the live one |
| 向 / 索 | vectors / search index | read the store's own docs before changing an index |
| 修 | hotfix | a red test first, the smallest fix, then the full lane |

Your own set will differ; `chatlog seed` writes one plain example (`sit/ask-first`) to start from.

## 4. Invariants

1. A hook never breaks a session: it exits 0, keeps its own time budget, logs a failure and spools a row it cannot write.
2. Every store has one writer: the server. Hooks and the MCP process reach it over the socket.
3. Rules are data: the hooks know key shapes, never content.
4. A note is a pointer, and a hit is the past: check it against the source before saying it.
5. Nothing is dropped in silence: a skipped step says `degraded`, a cut list says `truncated`, a stale note says `stale`.
6. Every outside input of a step (clock, socket, file) has a fake, so a step is tested offline on a fixture.

## 5. Where each part is described

- Hooks, the events, what each injects, the hook notes: [hooks.md](hooks.md)
- The wake (the whole load after a compaction or `/clear`): [wake.md](wake.md)
- Gates (a refused call or a blocked stop, from notes): [gates.md](gates.md)
- How notes are written and read day to day: [playbook.md](playbook.md)
- Conditional writes, long notes: [kv-cas.md](kv-cas.md); the edge walk: [kv-walk.md](kv-walk.md)
- Queues and pub/sub on kv: [kv-queue.md](kv-queue.md); the live channel: [channel.md](channel.md)
