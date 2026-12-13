# Named sessions: start, restore, clear instead of compact
Up: index.md

Why: a Claude Code session that runs in a tmux session of its own name can be found again after a crash, and can trade
an automatic compaction for a clean `/clear` followed by a wake from memory. Both need someone to type into the session's
own pane. Until now small shell scripts beside chatlog did it; this page is the design of the same behaviour inside the
chatlog binary, so a machine with chatlog installed has it without those scripts.

## Pipes
```
chatlog session start|restore [NAME]  : name rule -> state dir (restore: last id) -> plan (argv, env) -> tmux port: kill NAME, new NAME, type the resume command later (--wake), attach
SessionStart hook (in tmux)           : event JSON (session_id) + $TMUX_PANE -> tmux port: session name -> state dir: NAME = id
chatlog compact-now [NAME]            : kv cursor note (role cursor + NAME) written at (store) + clock -> fresh? -> state dir: NAME.compact
Stop hook (in tmux)                   : state dir NAME.compact present -> remove it -> tmux port: type /compact later
PreCompact hook, hooks.compact=clear  : $TMUX_PANE set -> block (exit 2, reason) + tmux port: type the clear command, then the resume command later
```
What is typed is a text of `system/` (docs/system.md): the clear command is `system/text/clear-command` (default
`/clear`), the resume command `system/text/resume-command` with `{name}` the session's NAME (default none: nothing is
typed after the clear, nor by `--wake`). The cursor note is the role `cursor` + NAME (default `cursor/NAME`); the
refusal and the block reason are the texts `compact-refused` and `compact-blocked`.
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
- NAME: letters, digits, `_`, `-` (no `.`: tmux makes `.` and `:` into `_`), up to 64, the first a letter or a digit. The default is the current folder's last
  part with every other character made `-`, the leading characters that are not a letter or a digit dropped, cut to 64,
  and `claude` when nothing is left (`/`, `/x/...`). A NAME given that breaks the rule is refused (exit 2).
- A session id is a lowercase UUID (8-4-4-4-12 hex); another shape is never recorded, and a record that holds another
  shape is read as no record. The record's first line is the id; a missing newline is fine.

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
  (switched to it inside tmux). `--wake` has a detached typist queued for the resume command (none set: nothing typed,
  and a note says so).
- A hook part never changes what the hook prints or records and does nothing outside tmux or in a non-interactive child
  (`CLAUDE_CODE_ENTRYPOINT` sdk-*); its one effect on the hook's exit is PreCompact's block (exit 2).
- With `hooks.compact` unset nothing new happens at PreCompact; with `clear`, inside tmux, the compaction is blocked and
  the clear command then the resume command (when one is set) are queued; outside tmux it is never blocked.
- `compact-now` writes the marker only when the cursor note of NAME (any project) was written within `cursor_fresh`.

## DEFERRED
- Whether the typed line reached the pane is not checked (tmux answers before the TUI reads it); a pane that dies
  during the pause before `/clear` leaves PreCompact's block with nothing typed.
- A session not started in tmux (no `$TMUX_PANE`) gets none of this: start it with `chatlog session start`.
- `chatlog install` does not write session.json or hooks.compact: they are the user's choice.
- The cursor is read from the store through the server's socket when it answers, else from the local data dir (an
  existing chatlog.db only; opening it runs the store's own migrations, there is no read-only open yet).
- The session's program starts with the tmux server's environment plus session.env, not the caller's shell.
- `session start|restore NAME` run from inside tmux session NAME kills its own caller first: run it from another
  terminal.
- Two PreCompact events before `/clear` lands queue two typists (two `/clear`).
- A marker older than cursor_fresh is dropped by the next Stop; the typist failing to start puts the marker back.
- The state is per data dir: two tmux servers with one session NAME share one record.
- `hooks.compact` lives in config.json as asked: an older chatlog refuses a config.json naming it (its hook then runs on
  defaults); session.json, a side file, has no such cost.

## Cases (each a test on the Fake port; the ones marked * are a selftest case of the scripts this replaces)
Session: S1* no NAME: the folder's last part (`/home/u/code/my proj` gives `my-proj`); S2* `/` gives `claude`; S3* a folder
starting with a dot: the dot dropped (`/x/.dots` gives `dots`); S4* a NAME with a space is refused; S5* a NAME starting
with `-` is refused; S6* restore with no record: a new session (`-n NAME`); S7* start (no restore) with a record: a new
session; S8* restore: the recorded id is resumed (`--resume ID -n NAME`); S9* restore with a record that is not an id: a
new session; S10* restore: a record without a newline is read; S11 restore with none says so; S12 a running tmux session
NAME is killed first; S13 `--wake` queues the resume command for the session after wake_delay (none set: nothing typed, a note says so); S14 outside tmux the terminal
attaches (new-session -A), inside it the session is made detached and switch-client goes to it; S15 the arguments after
`--` reach claude after the session arguments; S16 the server is started when it does not answer; S17 command, args and
env come from session.json, default plain `claude`.
SessionStart: R1* the id is recorded under the tmux session's name; R2* a bad id is refused; R3* a bad name is refused;
R4* outside tmux nothing is recorded and the hook exits 0; R5 a later /clear's id replaces the record.
PreCompact: P1* clear, outside tmux: not blocked (exit 0); P2* clear, inside tmux: blocked (exit 2), the reason on stderr
is the text compact-blocked; P3* inside tmux the clear command then the resume command are typed into its own pane (`$TMUX_PANE`),
the clear command after clear_delay and the resume command clear_wake_delay later (none set: the clear command alone); P4 hooks.compact unset: no block, nothing typed;
P5 a tmux name breaking the rule: the resume command is typed with no name, the block holds; P6 manual and auto alike.
compact-now: N1* outside tmux with no NAME: exit 2; N2* no fresh cursor: refused (exit 1), no marker; N3* a fresh cursor:
queued (exit 0), the marker left; N4* a bad NAME: exit 2; N5* a cursor read that fails or answers what is not a count:
refused (exit 1), no marker; N6 NAME defaults to the tmux session of `$TMUX_PANE`; N7 a cursor older than cursor_fresh or
deleted does not count; N8 the cursor of any project counts.
Stop: T1* no marker: nothing typed; T2* the marker: `/compact` typed into its own pane; T3* the marker is gone after; T4
outside tmux nothing; T5 a tmux name breaking the rule: nothing; T6 every hook part leaves the hook's exit 0 and output as
they were (PreCompact's block alone exits 2).
