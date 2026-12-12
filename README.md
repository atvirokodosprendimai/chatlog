# chatlog

```
CHATLOG AND ITS MCP ARE A FIRST CLASS TOOL. LOSING CONTEXT IS EXPENSIVE. A TOOL CALL IS CHEAPER THAN LOST CONTEXT.
SEARCH AND WRITE THE HISTORY BEFORE YOU GUESS, AND KEEP STATE IN IT AS YOU GO.
  - Recall before answering: chat_search with the user's own words (kv_search for your notes), then say the hit's id or "nothing".
  - Write state as it happens: kv_write what you are doing, what is done and what you learned, in the same turn.
  - A hit is what was said then, not the state now: check it against the code before relying on it.
```

The record of what you and Claude Code said and did, kept on your machine, searchable by exact words and (with an
embedder) by meaning, and recalled by Claude itself through MCP: what was decided last week, why a file looks the way it
does, what the session was doing before a compaction. After a compaction, a `/clear` or a new session, the previous turns
come back automatically, with their tool calls.

Licence: AGPL-3.0-only (see `LICENSE` and `NOTICE`). Copyright (C) 2026 Atviro kodo sprendimai.

## Index

- BOOTSTRAP.md | session | 2026-12-11 | ttl=4 | ptr=BOOTSTRAP.md | a working start: install and load, the thinking model and one turn (for CLAUDE.md), what to store where, situations sit/<g>, a starter set of situations, hook notes, the act gate and the wake as one kv_write, what to do when something new is needed; read first on a new machine or for a new user
- AGENTS.md | session | 2026-11-25 | ttl=4 | ptr=AGENTS.md | how an agent organises and searches memory: chatlog (record + kv notes) vs a project's md tree, header lines, read and write rules
- docs/index.md | session | 2026-12-08 | ttl=4 | ptr=docs/index.md | the project memory and design notes: where work stopped (open.md), mistakes, playbook, hooks (and the knowledge piece), wake (two layers: global thinking, then the project's own specifics), gates, kv queues and the MCP channel with its knowledge lines (channel.md), named sessions in tmux (session.md: start/restore, PreCompact clear, compact-now); open first in a new session
- packaging/hermes-plugin/chatlog/README.md | session | 2026-11-29 | ttl=4 | ptr=packaging/hermes-plugin/install.sh | chatlog as the memory of a Hermes profile, beside Claude Code on the same server and store: recall each turn, Hermes's own state.db read as exchanges (`chatlog install --hermes`), turn notes only without that

## Install

Pick one; then restart Claude Code.

    # Homebrew (macOS, Linux)
    brew tap atvirokodosprendimai/chatlog https://github.com/atvirokodosprendimai/chatlog && brew install chatlog
    chatlog install --bin "$(brew --prefix)/bin/chatlog" && chatlog doctor

    # the release binary, no Go needed (macOS arm64/Intel, Linux amd64/arm64)
    curl -fsSL https://raw.githubusercontent.com/atvirokodosprendimai/chatlog/main/install.sh | sh

    # Hermes Agent too (optional, beside Claude Code, the same server and store)
    packaging/hermes-plugin/install.sh

    # from a checkout, built with Go
    git clone https://github.com/atvirokodosprendimai/chatlog && cd chatlog && ./install.sh

Or tell Claude Code: "read INSTALL.md in the chatlog repository and follow it". `chatlog install` puts 8 hooks into
`~/.claude/settings.json`, the MCP server into `~/.claude.json`, the skill into `~/.claude/skills/chatlog/` (each file
backed up first, other entries untouched, `$CLAUDE_CONFIG_DIR` honoured) and the starter notes into the history; the
scripts also read the history that already exists (`chatlog ingest --all`) and run `chatlog doctor`.
`--dry-run` shows what would change; `chatlog install --uninstall` takes it all out again.

A container image exists for running the MCP server without installing anything:

    docker run -i --rm --user "$(id -u):$(id -g)" -e HOME=/h -v ~/.local/share/chatlog:/data \
      -v ~/.claude/projects:/h/.claude/projects:ro ghcr.io/atvirokodosprendimai/chatlog mcp

## How it works

- **Hooks** (`chatlog hook <event>`, see `docs/hooks.md`): every prompt, tool call and session boundary is written to
  the database as it happens; each turn's transcript is pushed into the history when the turn ends, each tool call with
  its start, duration and error. The prompt gets the time (UTC, local, since the previous prompt) and the rule's first
  line; each tool result gets when the call started and how long it took. When a server answers on the socket the hook
  sends it the whole event and the server's store records it; else the hook writes SQLite itself, so no server needs to
  run, and a failing hook exits 0 and logs to `hooks.log`, so it never breaks a session.
- **Wake** (`chatlog wake --kind compact|clear|start`): at session start the hook injects a bounded digest (24000 bytes
  by default): the rule above, your notes, the latest exchanges with their tool calls, and the exact calls that fetch
  more. A compaction gets the most, a `/clear` only the notes.
- **Wake, whole** (`chatlog wake`, [docs/wake.md](docs/wake.md)): the wake list has two layers, global first. The global
  layer is four kinds of note in the global notes
  (`global/wake/file/<n>` a path, `global/wake/prefix/<n>` a kv prefix, `global/wake/step/<n>` a free line,
  `global/wake/follow/<n>` = `PREFIX DEPTH`: the notes kv_link relates to the keys under PREFIX, DEPTH hops either way,
  heads only, the walk of `kv_read follow`; `--follow N` for one run, 0 off), so every
  project and every machine that shares the notes loads the same thinking. The project layer is the same kinds in a
  project's own notes (`wake/<kind>/<n>`), its specifics, loaded after (`== GLOBAL`, then `== PROJECT <name>`; a project
  value `off` skips the global entry of its name; `chatlog wake load --layer project FILE` writes it). A prefix entry `examples/ heads` loads each key's head
  without its body (LOADED `examples=N heads`; a body is read with `kv_read full 1` before use), so a shelf of long bodies
  costs a few KB at wake. A situation with `sit/<g>/on/<n>` = `startup|compact|clear`
  is armed by that event and every later prompt, the user's or a cron tick, says `WAKE NOT DONE` until a `kv_write` of
  `sit/<g>/done` (the LOADED line) is newer. `chatlog wake --dump DIR` writes the list into pages of at most 24000 bytes to
  read in one parallel turn, with every kv key written or deleted in the 20 minutes before it (`wake.recent_minutes`).
  A new machine: install chatlog, then `chatlog wake load docs/wake-list.txt`.
- **Gates** ([docs/gates.md](docs/gates.md)): notes can turn on gates that refuse a tool call or block the end of a turn
  once when the session skipped a step it owes (the wake, a recall before acting or answering, a scout instead of
  searching by hand). Every gate is off until `hook/gate/<name>` = `on`; a write that turns gates off is never refused.
- **More commands**: `chatlog wake done "LOADED ..."` finishes an owed wake after checking the dump; `chatlog kv autolink`
  turns references inside values into links (`--similar` links under-linked notes to their nearest by the stored vectors),
  `chatlog kv sweep` soft-deletes stale notes; `chatlog kv lock PREFIX` makes a prefix append-only and `chatlog kv unlock`
  removes the lock ([docs/kv-lock.md](docs/kv-lock.md)); `chatlog score SESSION` counts
  a session's corrections; `chatlog day [DATE]` prints one day of every session as a readable log.
- **Server** (`chatlog server`): keeps the database current from every transcript (a scan every 30 s), makes vectors
  when an embedder is configured, and answers searches on a unix socket (mode 0600). `chatlog mcp` starts it when
  nothing answers and it exits after 2 idle hours, so there is no service to install (`CHATLOG_AUTOSTART=0` turns
  that off; `chatlog server --stop` stops it).
- **MCP** (`chatlog mcp`): `chat_search`, `chat_get`, `chat_tail`, `chat_status` over the history, `chat_archive` to restore
  an archived row; `kv_read`,
  `kv_write`, `kv_search`, `kv_link` for the session's own short notes. At initialize it sends the rules of use
  (`chatlog instructions --core`).
- **Skill** (`~/.claude/skills/chatlog/SKILL.md`): loads on "recall", "what did we decide", "where did we stop", after a
  compaction or a lost context, and says which tool answers which question.

One exchange = your message, then everything the assistant did (text, tool calls with output) up to its answer.
Project = the repository the session ran in (the nearest directory with a `.git`, else the directory itself), named by its root commit, so a renamed or moved folder is the same project. A project has aliases, the names you use for it: the folder's base name is added when its first exchange is stored; `chatlog project alias PROJECT NAME` adds one, `chatlog project alias -d NAME` removes one, `chatlog project ls` lists them, `chatlog project` shows the project of the current directory (so does `chatlog doctor`). An alias, a short sha (`[526abcd]`) or the key is accepted wherever a project is named: `chat_tail project=`, `chat_search repo=`, `kv_* project=`, `CHATLOG_PROJECT`. Two clones of one repository share a root commit and are one project unless `CHATLOG_PROJECT` splits them; exchanges stored before keys are matched by their folder name.

The key a repository root first got is kept for it in the store's root cache, so a repository whose history was replaced (a new root commit) stays the same project, as a renamed folder does. Callers that hold the store (the CLI, a local hook, the server for a request that sends only its cwd) read that cache before git; the MCP server and a forwarded hook resolve without the store and then ask the server for the cached key of their root (`GET /project?name=&root=`), so the MCP server's default project, the hooks and the CLI name one project in one directory. A server that does not answer leaves them git's key until the next start or event.

Notes (kv) belong to a project: a call reads and writes its own project's notes and the global ones. A key written under `global/` is global (it reads back without the prefix, and `global/` in a read names the global notes only); a project's own live note of a key wins over a global one; deleting it there shows the global one again (2026-12-11: before, a deletion muted it), so a project mutes a global note by writing its own value (`off` for a hook note). `project="*"` reads every project's notes, never writes. A project reads another project's notes without a copy in two ways: its own note `uses` (`deployments, billing`: `kv_read` and `kv_search` also read those projects, read-only, each row marked, the answer opening `uses: [..]`), and a link with `o_project` (`kv_link {s, p, o, o_project}`: `kv_read follow` reads `o` in that project). Both take a project's path under the workspace (the folder holding the projects: `deployments`, `deployments/etar_lt`, `../billing`) or its old names, and answers print the path. `CHATLOG_PROJECT=<name>` sets the project of a call, for an agent that works in a directory that is not its project: `<project>-fleet` keeps a fleet agent's notes out of the main project's wake digest and recall. Notes written before projects existed are global, as they were visible everywhere before.

Origin: the exchange typed into a subagent's window is `subagent`, the rest `main` (the user's own session). `chat_search`, `chat_tail` and the wake digest read `main` only, so what agents did never fills the user's context; `origin=subagent` or `all` widens a search or a tail.

Archive: a row can be archived, kept but hidden from every read (`chat_search`, `chat_tail`, the wake digest) because it is old and maybe no longer true. `chat_search archive=true` (`chatlog search --archive`) also searches it, and a hit says `archived: true`. The one way to change a row is `chat_archive id archived=false why=...`: it restores that row only, with a why that says what was checked, kept in the events table, and answers with the archived rows one link away (the same source drawer, the same entity of a fact, a replaced version), id and one line each, best linked first, at most 10 and a count of the rest. Nothing is restored for you: read each neighbour and restore the ones that still hold. `archived=true` puts a row back; `chatlog status` counts them.

Notes, beyond the above (`kv_read`, `kv_write`, `kv_search`, `chat_search`); the design, its invariants and its limits: [docs/kv-cas.md](docs/kv-cas.md).
- Every key read has `age` (`40s`, `25m`, `14h`, `3d`); a key past its optional `expires_at` (`kv_write expires`, any key; a span `12h`/`7d` or RFC3339), or without one a key under `now/`, `waits/`, `task/`, `todo/` or `promise/` (not `task/done/`) older than 12 h; the knowledge base (`fact/`, `known/`, `rule/`, `tool/`, `lib/`) is never stale unless it has an expiry, has `stale: true` (`store.KVStaleAfter`, `kvLivePrefixes`). With `at`, age is counted to `at`. `kv_read stale=1` lists only the stale keys. A delete is soft (a tombstone row): `with_deleted=1` on `kv_read` or `kv_search` returns it at its last value with `deleted_at`.
- **Conditions** (`kv_write if_absent: [keys]`, `if_value: {key: expected}`): checked in the write's own transaction; a refusal writes nothing and names each key with its value, time and the project it lives in. Claim a shared number: `if_absent: ["task/adr/7"]`.
- **Long notes** (`kv_write body: {key: text}`, at most 8 KiB; the `set` value stays the head and is required): `kv_read` shows `has_body`, the text with `full: 1`; `kv_search` indexes the head only.
- **By words** (`kv_search mode: fts`): the notes' keys and heads are also in a full-text index, so a lookup by words answers in milliseconds with no embedder, and a note is found as soon as it is written; the default, by meaning, is unchanged.
- **Several phrasings** (`kv_search queries: [text, ...]` beside `query`): each phrasing is searched and the hits joined by note at the best score, then cut to `limit`; at most 8 phrasings with `query`. Without it the answer is as before; an older server ignores it. Measured by meaning: three phrasings found 29 of 30 notes where one found 27.
- **Looking** (`kv_read keys_only: 1`, `changed_since: 1h|RFC3339`): key, age, bytes, stale without values; only the keys written or deleted since. Both combine with prefixes and `stale`. `limit: N` (no `context`) caps the answer: `{keys, truncated, total}`, the first N keys in key order, so a cut is never silent.
- `chat_search until` (exclusive, pairs with `since`) and `role: user|assistant|any` (a role matches by words in that role's text). The words, the invariants, the compat and the limits: [docs/kv-cas.md](docs/kv-cas.md).

**How it is meant to be used** (stores, note keys, value format, tasks as steps, waking up): `docs/playbook.md`.

## Recall by hand

    chatlog search "why did we drop the cache" [--since 2026-11-01] [--until 2026-11-12] [--role user|assistant|any] [--repo webshop] [--limit 10]
    chatlog wake --kind compact          # what a session sees after a compaction
    chatlog events --limit 20            # the latest hook records: prompts, tool calls with durations
    chatlog status

A hit is what was said then, not the state now: check it against the code.

## Hermes Agent

    chatlog install --hermes     # or {"homes": ["~/.hermes"]} in hermes.json beside config.json; then restart chatlog server

chatlog also reads Hermes Agent's own conversations: `$HERMES_HOME/state.db` (else `~/.hermes/state.db`) and each
profile's `profiles/<name>/state.db`, opened read-only (SQLite `mode=ro`, a reader of its WAL that waits at most 200 ms
for a lock Hermes holds, then leaves the file to the next pass), batch by batch from where it was left. Each Hermes
exchange (a user message up to the next one) is a normal exchange: `chat_search`, `chat_tail` and the wake digest find
it, Claude Code's sessions too; its uuid and source start with `hermes:`, its project is the repository of the session's
directory, or, without one, the profile's notes project (`chatlog.json` "project", else `<profile>-fleet`). Redaction is
the transcripts'. Off until opted in; `chatlog install --uninstall --hermes` takes it out. The homes live in their own
file, `hermes.json` beside `config.json`, never in `config.json`: a chatlog from before refuses a key it does not know,
and the same config and data dir must keep working with it (rollback). A tool's output is read up to 32768 characters,
the cut said in the text. Run chatlog as the user Hermes runs as: a reader of a WAL file may create its `-wal` and `-shm`
beside it, as Hermes itself does, and they take the file's owner. Open question: Hermes's `parent_session_id` (a
delegated subagent, or a session continued after a compression?) is not read yet; every Hermes session is origin
`main`, so `chat_search` finds all of them by default.

## Importing another memory

    chatlog import-aam FILE [--team T] [--wing W]... [--project-of wing=project]... [--dry-run]

Reads the SQLite file of a memory that keeps verbatim drawers and facts mined from them, read-only and streamed (a file
of hundreds of megabytes is never loaded whole), and stores each drawer as one **archived** row through the same path an
exchange takes: its chunks joined back into one text (the overlap of neighbours dropped), the facts it was mined from
appended as `subject predicate object (valid ...)` lines, an ended drawer marked `[ENDED date: reason; superseded by id]`,
the text redacted like any other, and a vector made by the server's embedder from the ordinary queue (`chatlog status`
shows them pending). Facts no drawer holds become documents of their own, grouped by source file, 40 to a document, in the
project named by the pseudo-wing `facts`. Vectors, closets and every other table of the file are ignored. A wing's project
is its name without `wing_`, or what `--project-of wing=project` says; `--wing` limits the import to some wings. Safe to
repeat: a drawer is stored once by its id, a second run changes nothing, and a row someone restored is not archived again.
The rows keep the links that joined them in the source (a shared entity of a fact, the same source file, a replaced
version); `chat_archive` lists them when it restores one row. `chatlog search --archive` finds them meanwhile.

## Search quality

Full-text search (SQLite FTS5, words weighted over the answer over tool output) works with nothing else. For search by
meaning, run a [TEI](https://github.com/huggingface/text-embeddings-inference) embedder (e.g. bge-m3) and reranker and
set them in `config.json`. Vector and full-text lists are fused by reciprocal rank and the top 50 reranked; a step that
does not run is named in `degraded`. `chatlog eval FILE` scores the variants on your own questions
(`[{"q": "...", "expect": ["<uuid>"]}]`).

## Configuration

`${XDG_CONFIG_HOME:-~/.config}/chatlog/config.json` (or `$CHATLOG_CONFIG`), every key optional; unknown keys are refused
(install, uninstall and doctor still run on defaults, with a warning, so a broken file can be repaired). The side files
beside it, `wake.json` and `hermes.json`, are read by one reader: an unknown key there is a warning, never a refusal, so a
newer chatlog may add one and a rollback keeps working (`chatlog doctor` prints its config line WARN, with the file and
the key, and exits non-zero):

```json
{
  "sources": ["~/.claude/projects"],
  "since": "2026-01-01",
  "tei": "http://127.0.0.1:8080",
  "reranker": "http://127.0.0.1:8081",
  "timezone": "Europe/Paris",
  "hooks": {"off": ["time", "tools", "ingest", "recall"], "max_field_bytes": 2000, "wake_bytes": 24000, "context_window": 200000, "sleep": 0.6}
}
```

The Hermes homes to read are not a key of this file: they are `hermes.json` (see "Hermes Agent" above).
`since` empty (the default) reads the whole existing history on the first `ingest --all`. `hooks.off` turns pieces off:
`time` (the injected clock), `tools` (tool call records), `ingest` (the transcript pushed at turn end), `recall` (the
session-start digest), and the knowledge pieces `notes`, `prompt`, `karma`, `check`, `context` (below). `hooks.context_window`
(tokens of your model's context, default 200000) and `hooks.sleep` (the share of it at which the meter says to sleep,
default 0.6) tune the `context` piece; `hooks.karma_bytes` (default 8192) caps the linked notes `karma` prints whole at a
matched situation, each once a session while its value stands (docs/hooks.md). Environment: `CHATLOG_DIR` (data dir), `CHATLOG_SOCKET`, `CHATLOG_CONFIG`,
`CHATLOG_AUTOSTART=0`. `CHATLOG_SOCKET` also routes hooks: a server answering there records them (docs/hooks.md).

## Knowledge in kv

The hooks apply rules you keep in the notes; a new rule is a `kv_write`, not a code change. Key shapes, one example each
(the long form is docs/playbook.md, "Knowledge in kv"; `chatlog seed` writes a starter of each):

| Key | Example value | Does |
|---|---|---|
| `hook/prompt/01` | `use the file tool, not cat, for every file read` | printed with every prompt |
| `sit/ask-first` | `a force push \| stop and ask first` | the situation: what \| move |
| `sit/ask-first/words/1` | `force.?push` | a prompt that matches brings the situation |
| `sit/ask-first/sig/1` | `Bash :: git +push .*--force` | a tool call that matches (`TOOLRX :: INRX`) brings it, before the call; keys linked to `sit/ask-first` (`kv_link ... applies_to`) come with it, `lib/<n>/*` once a session |
| `hook/check/rule/01` | `Bash :: ^cat\s+\S+\.go :: file read through the shell` | the turn that ends with such a call is told so at the next prompt |

Also built in: a state change with no `kv_write`, and a short prompt answered with no `chat_search`/`kv_search`/`kv_read`,
are named at the next prompt; every prompt carries a context meter and, past `hooks.sleep`, `SLEEP NOW`. A situation is a
cause and its consequence, not a list of faults: it is whatever you want to happen when that prompt or tool call does.

## Privacy

- **Where**: `${XDG_DATA_HOME:-~/.local/share}/chatlog` (or `$CHATLOG_DIR`), mode 0700: `chatlog.db` (SQLite: exchanges
  with their whole text, hook records, notes, and every vector, in its `chunks` table), `hooks.log`, `server.log`, a
  `spool.jsonl` only while the database was locked; `vectors/` and `kv-vectors/` from an older version, read until
  `chatlog doctor --fix` has copied them into `chatlog.db` (docs/vectors.md), then never needed again. The socket is
  under `$XDG_RUNTIME_DIR` or a private per-user temp dir. Nothing leaves the machine, except the texts sent to an
  embedder and reranker you configure.
- **What**: your prompts and the assistant's answers and tool calls as Claude Code's transcripts hold them (thinking is
  not kept); per tool call its name, start, duration and the first `max_field_bytes` of its input and output.
- **Redaction**: best-effort, by shape, before anything is stored: private keys, API keys and tokens of known formats,
  JWTs, `Authorization`, `Cookie` and `X-Api-Key` header values, `password=`, `token:`, `pass=`, `auth:`, `session=`
  style pairs, URL passwords. A tool call that touches a dotenv file (`.env`, `.env.*`, `.envrc`, `*.env`) keeps only
  the file's name. A password typed as plain prose passes.
- **Forget**: `chatlog forget --session ID` or `--before DATE` deletes exchanges, hook records and vectors (stop the
  server first). Claude Code's own transcripts (`~/.claude/projects`) are not chatlog's: delete them there.
- **Export**: `chatlog export [--session ID] > history.jsonl`.
- **Everything**: delete the data dir.

## Commands

    chatlog install [--dry-run] [--uninstall] [--hermes]   wire into Claude Code / take out; --hermes: read Hermes Agent too
    chatlog doctor                              check the install
    chatlog hook EVENT                          what the hooks run (stdin: the event's JSON)
    chatlog wake --kind compact|clear|start     the session-start digest
    chatlog wake [--dump DIR] | load [--layer project] FILE   the wake list, global then project layer, loaded whole (pages, LOADED counts) / one layer written from a file
    chatlog seed [--dry-run]                    the starter notes, where absent
    chatlog ingest --all | FILE...              read existing transcripts once, from where each was left
    chatlog server [--once] [--idle D] [--stop] ingest, embed, serve the socket
    chatlog mcp                                 the stdio MCP server
    chatlog search QUERY | status | events | export | forget | instructions [--core] | eval FILE

## Development

`go test ./...` (the install tests run the built binary in a throwaway HOME; `words_test.go` keeps one organisation's
name out of the tree), `B=<binary> sh test/spec_test.sh` (black-box tests written from the spec), `sh
scripts/release-build.sh vX.Y.Z` (the release tarballs and `SHA256SUMS`, CGO off), `packaging/homebrew/` (the
generator of `Formula/chatlog.rb`: this repository is its own tap). CI: `.github/workflows/`.
