# Named sessions: start, restore, clear instead of compact
Up: index.md

Why: a Claude Code session that runs in a tmux session of its own name can be found again after a crash, and can trade
an automatic compaction for a clean `/clear` followed by a wake from memory. Both need someone to type into the session's
own pane. Until now small shell scripts beside chatlog did it; this page is the design of the same behaviour inside the
chatlog binary, so a machine with chatlog installed has it without those scripts.

## Pipes
```
chatlog session start|restore [NAME]  : name rule -> state dir (restore: last id) -> plan (argv, env) -> tmux port: kill NAME, new NAME, type /wakeup later, attach
SessionStart hook (in tmux)           : event JSON (session_id) + $TMUX_PANE -> tmux port: session name -> state dir: NAME = id
chatlog compact-now [NAME]            : kv now/cursor/NAME written at (store) + clock -> fresh? -> state dir: NAME.compact
Stop hook (in tmux)                   : state dir NAME.compact present -> remove it -> tmux port: type /compact later
PreCompact hook, hooks.compact=clear  : $TMUX_PANE set -> block (exit 2, reason) + tmux port: type /clear, then /wakeup NAME later
```
The hook parts run in the hook process (`chatlog hook EVENT`), never on the server: only the hook process has the
session's `$TMUX_PANE`. They run after the event is recorded (forwarded or local), so the record is the same as before.

## Ports (internal/session)
- `Tmux`: the only place tmux is executed. Real runs the tmux binary; Fake records every call. One method types lines
  into a pane later from a detached process (its own session, not waited for), so the hook can end first.
- The environment (`TMUX_PANE`, `TMUX`) and the clock come in as arguments. The state dir is `<data dir>/session/`.

## State
- `<data dir>/session/<NAME>`: the id of the last session that started in tmux session NAME (also after /clear, which
  gives a new id). One writer: the SessionStart hook. Written whole (temp file + rename).
- `<data dir>/session/<NAME>.compact`: the marker compact-now leaves; the Stop hook removes it.
- NAME: letters, digits, `.`, `_`, `-`, up to 64, the first a letter or a digit. The default is the current folder's last
  part with every other character made `-` (`claude` for `/`); one that still breaks the rule is refused with the rule.
- A session id is letters, digits and `-`, up to 128; another shape is not recorded.

## Config
- `config.json` `hooks.compact`: `""` (default: PreCompact does what it always did) or `"clear"`. Another word is refused
  by Load. An older chatlog refuses a config.json naming the key: set it only once every chatlog reading the file knows it.
- `session.json` beside config.json (a side file, as wake.json, so a rollback still reads config.json):
  `{"session": {"command": "claude", "args": [], "env": {}, "wake_delay": "20s", "clear_delay": "2s",
  "clear_wake_delay": "4s", "compact_delay": "2s", "cursor_fresh": "10m"}}`; every key optional, shown with its default.
  An unknown key is a warning, a duration that does not parse or is negative an error.

## PROMISE
- `session start` returns after tmux holds a session NAME running the configured command with `-n NAME` (restore:
  `--resume ID -n NAME` when an id is recorded), every older tmux session NAME gone, and the terminal attached to it
  (switched to it inside tmux). `--wake` has a detached typist queued for `/wakeup NAME`.
- A hook part never changes what the hook prints or records, never makes a hook fail, and does nothing outside tmux.
- With `hooks.compact` unset nothing new happens at PreCompact; with `clear`, inside tmux, the compaction is blocked and
  `/clear` then `/wakeup NAME` are queued; outside tmux it is never blocked.
- `compact-now` writes the marker only when `now/cursor/NAME` (any project) was written within `cursor_fresh`.

## DEFERRED
- Whether the typed line reached the pane is not checked (tmux answers before the TUI reads it).
- A session not started in tmux (no `$TMUX_PANE`) gets none of this: start it with `chatlog session start`.
- `chatlog install` does not write session.json or hooks.compact: they are the user's choice.
- The cursor is read from the store through the server's socket when it answers, else from the local data dir.

## Cases (each a test on the Fake port)
Session: S1 NAME defaults to the folder's last part; S2 other characters made `-`; S3 `/` gives `claude`; S4 a NAME
breaking the rule is refused; S5 a running tmux session NAME is killed first; S6 start runs `claude -n NAME`; S7 restore
with a recorded id runs `--resume ID -n NAME`; S8 restore with none says so and starts new; S9 `--wake` queues
`/wakeup NAME` after wake_delay; S10 attach outside tmux, switch-client inside; S11 the arguments after `--` reach claude;
S12 the server is started when it does not answer; S13 command, args and env come from session.json.
SessionStart: R1 inside tmux the id is recorded under the tmux name; R2 a later /clear's id replaces it; R3 outside tmux
nothing; R4 an id of another shape is not recorded.
PreCompact: P1 hooks.compact unset: no block, nothing typed; P2 clear inside tmux: exit 2, the reason on stderr, `/clear`
after clear_delay and `/wakeup NAME` after clear_wake_delay more; P3 clear outside tmux: no block; P4 manual and auto alike.
compact-now and Stop: N1 NAME defaults to the tmux session; N2 outside tmux with no NAME: exit 2, nothing left; N3 no
cursor: exit 1, no marker; N4 a cursor older than cursor_fresh: exit 1; N5 a fresh cursor: the marker, exit 0; N6 a bad
NAME refused; T1 Stop with the marker: removed, `/compact` after compact_delay; T2 Stop without it: nothing; T3 Stop
outside tmux: nothing; T4 every hook part exits 0 and prints nothing.
