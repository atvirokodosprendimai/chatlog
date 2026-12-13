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

## 3. Rules as data: situations

A **situation** is a plain cause and effect stored as notes: when this happens, show that. Its notes live under the
prefix that holds the role `situations` (section 4; default `situation/`, the examples below use `sit/`). Its name is one
short key, a word or any token without spaces; the name is only a handle, its meaning is the note's value.

| Key | Value | What it does |
|---|---|---|
| `sit/<g>` | `WHAT \| move: ...` | the situation: what happened and what to do |
| `sit/<g>/words/<n>` | a regex over the prompt | a prompt that matches fires the situation |
| `sit/<g>/sig/<n>` | `TOOLRX :: INRX` | a tool call that matches fires it, before the call runs |
| `sit/<g>/on/<n>` | `startup\|compact\|clear` | a session event arms it (the wake) |
| `kv_link rule/<x> applies_to sit/<g>` | | the rule is printed with the situation |

One firing, step by step (the values shortened):

```
tool call "git commit -m ..."  ->  sit/commit/sig/1 = "Bash :: \bgit\s+(commit|merge|push)\b" matches
  ->  print sit/commit = "COMMIT OR PUSH | move: on a branch, commit each small step, push when done"
  ->  print every rule linked applies_to sit/commit
  ->  write one event row (so a situation that never fires can be found and dropped)
```

An example of what a set of situations can look like (names are free; pick your own):

| Name | Situation | Fires on |
|---|---|---|
| wake | wake | session start, compaction, `/clear`: load the whole memory before any work |
| short | short reply | a prompt of a few words: say how it was read, then act |
| design | design question | words like design, architecture, a new tool: recall first, write the pipe first |
| commit | commit, merge, push | a git command that changes history |
| test | test on a host | `go test`, builds |
| edit | edit through the shell | `sed -i`, heredocs into files: use the file tool |
| memory | write memory | `kv_write`: short values, pointers, links |
| agent | brief an agent | an agent call: what the brief must carry |
| debug | debug, performance | words like slow, trace, benchmark: measure, do not guess |
| prod | production | a command against a production host: read only, a write needs a person's word |
| data | a running system's data | read it through the system's own API, never its files |
| config | config, network | compose files, `.env`: read secrets by key names only |
| bulk | export, bulk write | bulk writes go to a new generation, never into the live one |
| hotfix | hotfix | a red test first, the smallest fix, then the full lane |
| etl | pipeline, ETL | words like etl, kiss, offline, pipeline: Q -> T -> Q, the shortest pipe of what exists, a pure T tested offline In -> Out |
| search | search index, vectors | words like index, mapping, vector, embed: read the store's examples note first |
| ask-first | destructive command | a force push, a drop, a recursive delete: stop, say what it touches, wait for the person's word |

`chatlog seed` writes one plain example (`ask-first`) to start from.

## 4. Roles and texts: the user's vocabulary lives in memory

The code never names a shelf of one user's setup. It knows ROLES (the shelf of hook notes, the prefixes whose notes go
old, the word that marks a repeated mistake), and one note per role says which prefix, list or word plays it:

```
global/system/<role> = <value>     global/system/hooks = hook/    global/system/situations = sit/
```

`situations = sit/` is the value used in this example: the situations prefix is a role (default `situation/`), and a user
who renames it keeps the same entry key `sit`.

- A role with no note reads its plain general default, so a fresh install works with no note at all.
- A user sets their vocabulary with ONE `kv_write` of `global/system/<role>` keys and reads it back with `kv_read`; a
  careful move adds `if_value`. No other note changes, and nothing moves: a role says only where chatlog reads.
- One holder per role (a key has one value); no two single-prefix roles resolve to one prefix.
- Texts (instructions, wake, gate, hook and MCP messages) are notes too, `global/system/text/<name>`: the body (else
  the value) is the text, and its `{name}` placeholders are filled by the one Fill; no note reads the plain default.
- A wake list never loads the prefix that holds `situations`: situation notes are printed when they fire, not at wake.

The full contract (the role table, the texts, defaults, PROMISE): [system.md](system.md).


## 5. Invariants

1. A hook never breaks a session: it exits 0, keeps its own time budget, logs a failure and spools a row it cannot write.
2. Every store has one writer: the server. Hooks and the MCP process reach it over the socket.
3. Rules are data: the hooks know key shapes, never content; the prefixes they read come from roles, never from code.
4. A note is a pointer, and a hit is the past: check it against the source before saying it.
5. Nothing is dropped in silence: a skipped step says `degraded`, a cut list says `truncated`, a stale note says `stale`.
6. Every outside input of a step (clock, socket, file) has a fake, so a step is tested offline on a fixture.

## 6. Where each part is described

- Roles and texts kept in memory (`global/system/<role>` and `global/system/text/<name>` notes, written with `kv_write`): [system.md](system.md)
- Hooks, the events, what each injects, the hook notes: [hooks.md](hooks.md)
- The wake (the whole load after a compaction or `/clear`): [wake.md](wake.md)
- Gates (a refused call or a blocked stop, from notes): [gates.md](gates.md)
- How notes are written and read day to day: [playbook.md](playbook.md)
- Conditional writes, long notes: [kv-cas.md](kv-cas.md); the edge walk: [kv-walk.md](kv-walk.md)
- Queues and pub/sub on kv: [kv-queue.md](kv-queue.md); the live channel: [channel.md](channel.md)
