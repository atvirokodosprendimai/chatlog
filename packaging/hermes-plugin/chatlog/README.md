# chatlog memory provider for Hermes

chatlog as the memory of a Hermes profile (upstream issue #3), beside Claude Code on the same chatlog server
and store. The MCP server is best-effort: the agent must decide to call `chat_search`. This provider makes
recall structural: every turn, the top matching excerpts of past conversations are injected into context with
no tool call. The turns themselves are read by the chatlog server from Hermes's own `state.db`, as it reads
Claude Code's transcripts (`chatlog install --hermes`), so `chat_search` finds them from Hermes and Claude alike.

- **Local only.** HTTP over chatlog's unix socket. No network, no cloud, no
  credentials. `is_available()` checks binary + data dir + a socket that answers.
- **Honest recall.** A hit is what was said then, not the state now. Every hit
  carries its id and is marked an excerpt (`chat_get(id=N)` reads the whole
  exchange); stored chunks may be cut, so a hit is never presented as complete
  evidence. When retrieval degrades (e.g. the embedder is down), the block says so.
- **One store.** Turns are chatlog exchanges, read by the server from `$HERMES_HOME/state.db` (read-only, from where
  it was left). While the server does not read this profile's state.db (not opted in, or a chatlog from before it),
  the provider keeps each turn as a note instead, as it did before: `session/<id>/<stamp>-<n>`, a one-line head and
  the turn as its body, within the server's byte limits, secrets scrubbed by Hermes's own redactor first
  (`turn_notes`, below). Notes written that way stay readable. The installer turns Hermes's built-in MEMORY.md /
  USER.md store off, so the agent remembers with the chatlog MCP `kv_write`; with the built-in store kept on
  (`--keep-builtin`), its writes are mirrored into `memory/` notes.
- **Recall first.** The system prompt tells the agent: when context is missing, search chatlog
  (`chat_search`, `kv_search`) before guessing. The first turn's recall also brings the profile's notes, found by
  their words (`kv_search mode fts`, milliseconds) on a server that has that index.
- **Failure is visible.** A dead server mid-session injects a marked
  "recall unavailable" note naming the cause, never a silent empty block; a failed write is a warning.
- **Multiplex-safe.** One instance per profile load; all state per-instance.
  Subagent, cron and flush contexts recall read-only; only the primary writes.
  `shutdown()` waits for pending writes, so a one-shot run keeps its last turn.

The chatlog MCP tools stay mounted for deliberate queries; this provider adds
the automatic path and exposes no duplicate tools.

## Install

```sh
packaging/hermes-plugin/install.sh            # --dry-run: say what it would do; --keep-builtin: keep MEMORY.md
```

It copies `chatlog/` to `$HERMES_HOME/plugins/chatlog/` (default `~/.hermes`; the old copy and config.yaml are
backed up to `$HERMES_HOME/backups/` first), sets `memory.provider: chatlog`, turns the built-in store off, mounts
the chatlog MCP server if the profile has none, and prints `hermes memory status`. It changes nothing of chatlog:
no Claude Code setting, hook or MCP entry, no data. The chatlog server must be running (`chatlog server`). For
the server to read this profile's conversations, run `chatlog install --hermes` once (it adds `$HERMES_HOME` to
chatlog's hermes.json, beside its config.json) and restart `chatlog server`; until then the provider keeps a note per turn.

## Configuration

| Setting | Source (first wins) | Default |
|---|---|---|
| data dir | `CHATLOG_DIR` env | `${XDG_DATA_HOME:-~/.local/share}/chatlog` |
| socket | `CHATLOG_SOCKET` env | derived from data dir (as the CLI does) |
| project | `CHATLOG_PROJECT` env → `$HERMES_HOME/chatlog.json` | the profile's name (`hermes` for `~/.hermes`); the server files this profile's exchanges under the same name plus the `agent_suffix` role (none by default): with a suffix set, set `project` to match |
| turn_notes | `CHATLOG_TURN_NOTES` env → `$HERMES_HOME/chatlog.json` `turn_notes` | `auto`: a note per turn only while the server does not read this profile's state.db; `on` always (the behaviour before), `off` never |

The project isolates this profile's notes from other profiles' and from the
shared global notes; any chatlog client reads them with `kv_read project=<it>`. Recall searches all
transcripts; notes are searched within the project.

## Verify

```sh
hermes memory status           # chatlog installed ✓ available ✓
python3 packaging/hermes-plugin/chatlog/test_provider.py   # live-socket checks, in a project of their own, cleaned up
```

Acceptance (issue #3): a new session gets recall with no tool call; status
numbers do not move from re-ingest; failure degrades visibly; truncation marked.

## Backup

`backup_paths()` returns the chatlog data dir, so `hermes backup` captures the
archive together with the profile.