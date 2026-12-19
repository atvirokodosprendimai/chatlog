# Wake: the whole load, owed until done

Why: a wake must load every standing rule whole, not a search's partial hits; it must happen whatever starts the session
(a scheduled tick, not only the word "wakeup"); it must work the same on a new machine once chatlog is installed; and the
pages are read in parallel, so the load is fast.

## Words

- **wake**: the session loads, whole and not in part, everything its list names: files, kv prefixes, a few free steps.
- **event situation**: a situation (`sit/<g>`) with `sit/<g>/on/<n>`, a regex that must match the whole SessionStart
  source (`startup`, `resume`, `clear` or `compact`); `startup|compact|clear` is a wake. Without any `on/` key a
  situation is what it was: it fires per match and is not sticky.
- **armed**: a situation whose event fired for this session and which it has not finished. The hook writes
  `sit/<g>/armed/<S>` (value: the source and the time; S = the first 8 characters of the hook's `session_id`, lower-cased,
  when the id is 8 or more of `[0-9a-f-]`; the key expires in 7 days) into the project's notes when the event fires. A
  session with no such id writes the legacy per-project `sit/<g>/armed`, as an older binary does.
- **done**: a write of `sit/<g>/done/<S>` (value: the LOADED line) newer than the last arm. Armed minus done is what is
  owed, per session: `armed/<S>` is finished by a later `done/<S>` or a later legacy `done`; a legacy `armed` (an older
  binary still writes it, kept for one release) is finished by a later legacy `done` or the session's own `done/<S>`;
  another session's `armed/<X>` is never owed here. A second event writes the arm again, so it is owed again.
- **reminder**: while armed, every UserPromptSubmit, whoever sent the prompt (the user, a cron tick), carries one short
  line that names the group, the command `chatlog wake --dump DIR` and the key to write; and the situation line
  (`sit/<g>` what | move, its linked rules) as for a prompt that matched.
- **wake list**: two layers, read in this order. The **global layer**, in the global notes: `global/wake/file/<n>` a path
  (`~`, `$HOME`, `$PWD` expand; a file that is not there is printed MISSING), `global/wake/prefix/<n>` a kv prefix to read
  with full 1, `global/wake/step/<n>` a free line (a skill to call, chat_tail), `global/wake/follow/<n>` (below): the
  thinking every project shares, so every project and every machine that shares the notes has it. Then the **project
  layer**, in the project's own notes: `wake/file|prefix|step|follow/<n>`, the same kinds and the same numbering, that
  project's specifics. The wakeup is global thinking for all, then the project's specifics.
- **layer rules**: a project key with the name of a global one (`wake/step/01` beside `global/wake/step/01`) is an
  addition: both load, the global first. A project key whose value is `off` (spaces around it do not count; `OFF` is a
  value, not the switch) loads nothing and skips the global entry of its name for that project only: the dump says `OFF
  wake/<kind>/<n> (<the global value>)` at the head of the project section, and `OFF ... but the global list has no entry
  of that name` for an off that matches none. The match is by name, so renumbering the global list moves what an off skips:
  read the OFF lines after a global load. A project key of no list kind (`wake/files/01`) loads nothing and is said
  `IGNORED`. A file both layers list is read once, in the global layer, and named `ALSO GLOBAL` in the project's.
- **sections and LOADED**: the outline and the dump write `== GLOBAL: ...` then the global layer, `== PROJECT <name>: ...`
  then the project's (`none` when it lists nothing of its own). The LOADED line counts each layer:
  `LOADED global: files=4/4 lines=102 kv rule=36 | project webshop: files=1/1 lines=40 kv lib=34 off=1; skipped: ...`
  (`project <name>: none` with no project keys; `off=N`, `ignored=N` after the project's counts; a dump's `recent= runs=
  chat=` after one more ` | `). Nothing in chatlog parses it; `chatlog wake done` takes it, and the one-layer line of an
  older binary (`LOADED files=...; skipped: ...`) as well.
- **prefix filter**: a prefix entry may carry `fresh=<age>` (a Go duration: `72h`, `90m`) and `linked=<prefix>,<prefix>`, as
  `known/ fresh=72h linked=now/,waits/`: then only a key written within the age, or linked either way (kv_link) to a key
  under one of those prefixes, is loaded; the dump and the outline say `N older keys not loaded (kv_search or a scout for
  them)`. A plain prefix is read whole, as before. Another option, or an age that is not one, is refused by `chatlog wake
  load` with its line; written into the notes by hand, it is a `REFUSED` line of the wake (named among the skipped in
  LOADED) and the rest loads. A chatlog from before the filter reads such an entry as a prefix that matches nothing
  (`known/ fresh=72h linked=now/,waits/=0` in its LOADED line): it loads none of it, and fails nothing. The LOADED count
  of a filtered prefix is `name=loaded/total`, not `name=n`; nothing in chatlog parses the count.
- **heads**: a prefix entry may carry the bare word `heads`, as `examples/ heads` (with a filter too: `known/ heads fresh=72h`):
  every key it keeps is loaded as its head, the set value, and no body is read. A key that has a body is printed
  `key: head [body N B]`, and the dump and the outline say `heads only: kv_read a key with full 1 for its body before you use
  it`. The LOADED count is followed by `heads` (`examples=118 heads`, `known=3/9 heads`), so a reader knows the bodies were
  not loaded. A shelf of long bodies (verbatim docs) then costs a few KB at wake instead of most of the dump; a plain prefix
  still loads every body, byte for byte as before. `heads=` with a value is refused. A chatlog from before `heads` refuses the
  entry (a `REFUSED` line, the rest loads; one from before the filter reads a prefix that matches nothing), so deploy the
  binary before writing such an entry.
- **follow line**: `global/wake/follow/<n>` = `PREFIX DEPTH` (in a list file `follow now/ 2`) loads, after the prefixes, what
  kv_link relates to the live keys under PREFIX: every key within DEPTH hops (0..9), either way and whatever the predicate,
  heads only, each once at its nearest hop, as `=== KV follow now/ (2 hops over kv_link, both ways, from N keys: K keys, O
  objects, heads only)`, then per entry `key: head` (a far end that is no key, `chat:<id>`, `repo@sha`: `object NAME`, never
  walked on) and `  hop H: s p o`, the link that first reached it as it was written, so its direction reads off the line. A
  deleted key is never shown or walked on, nor what stands only behind it. The walk is `store.KVWalk`, the one `kv_read
  follow` takes (`follow DEPTH+1` there: the outline prints that call); its cap, 500, ends the section with a `CUT` line and
  the call. `chatlog wake --follow N` (dump and plain) walks every follow line N hops for that run; `--follow 0`, or a line
  of depth 0, walks nothing and prints no section (it still counts as following its prefix for scope notes, below). The LOADED line gains `follow=K`, the keys the sections printed (objects not
  counted; a key two lines reach counts twice), only while a follow line is on; with none the dump and the LOADED line are
  byte for byte as before. A line that does not parse is refused by `chatlog wake load`; written by hand, it is a `REFUSED KV
  follow` line, named `follow PREFIX` among the skipped. Owner's decision 2026-12-06 (two hops, related without direction,
  configurable, with a flag).
- **scope notes**: with the `scope` role set (docs/system.md; none by default, and then nothing below applies), a global
  note that links by the `scope_edge` word to a scope node (`<scope><name>`, or `global/<scope><name>`) is that scope's
  knowledge, not every project's. The dump leaves such a note out of every listed prefix (both layers, `heads` or whole)
  and out of the recent keys, unless at least one of its nodes is followed: a follow line of either layer whose prefix
  starts the node brings it back (`follow <scope><name> 1`; `follow <scope> 1` for every node; the match is by prefix;
  depth 0 follows the node without walking its links and adds no `follow=K`). A note with no scope edge, and a
  project's own note, load as before. A prefix that left notes out counts them after its count, `memo=262 heads
  scope-skipped=169`, and its header names the nodes and says a follow line that starts the node brings them; the
  recent part says `recent=K scope-skipped=N`, again only when N is above 0. With no scope note in a prefix or in the
  recent keys the dump and the LOADED line are byte for byte as before. **Promise**: with the scope role set, a wake
  loads no global note linked to a scope node its follow lines do not follow, and says how many it left out. Scope
  notes reach a session by its follow lines, never by default.
- **dump**: `chatlog wake --dump DIR` writes the files and every listed prefix, whole with bodies (a `heads` one without),
  and the follow sections, into `DIR/page-NN.txt`, each at most 24000 bytes, cut at line ends, and prints the pages and the
  LOADED counts. The session reads every page in one turn, in parallel: that is the speed.

## Why

A session that loads only what a search finds loses its rules after a compaction. A reminder that only a typed word
can start does not start from a cron tick or a new window. And a script outside chatlog is not on a new machine. The
state is two keys and a list in the notes, so the notes (already shared, searchable, versioned) are the only place a
new machine needs.

## Invariants

1. A hook exits 0 and stays inside its timeout (10 s; its own budget is 3 s). A failed arm is logged, never raised.
2. Nothing armed: the prompt's context has no wake line and no extra read (the notes under `sit/` are read already).
3. An armed reminder is at most 400 bytes per group, names at most 3 groups and then counts the rest in one more short
   line, and names `chatlog wake`. The SessionStart source it quotes is cut to 16 bytes.
4. Additive only: no schema change; a new key shape (`on/`, `armed`, `done`, `global/wake/`) that an older binary does
   not read and does not mind. A situation without `on/` behaves as before.
5. Done is the notes' own time: `done` newer than `armed` by the stamp the store gave each write; clocks of two machines
   are not compared (a clock stepped back between the two writes keeps the reminder until it catches up). A `done` in
   the project's notes and one under `global/` both count, the later of the two.
6. `chatlog wake` with a wake list prints the list; without one it prints the digest as before; `--digest`, `--kind`
   and `--bytes` ask for the digest (nothing that worked is refused). `--dump` or `--follow` with any of them, `--dump` with
   no DIR, `--follow` outside 0..9, or either with no list, is an error that says so: it never silently prints the other thing.
7. A page is at most 24000 bytes and the pages joined are the content; the page numbers have as many digits as the count
   needs (two at least), so the names sort as the pages read. A dump dir is made 0700 when it is not there; one that is
   must be a real directory of this user, closed to others, never a link, else the dump is refused. Dumps into one dir are
   serialised by a lock in it; a page is written under a temporary name and renamed into place, then the pages of an
   earlier dump that the new one does not replace are removed (only `page-N.txt`; other files stay). The reminder's dir is
   per user and per project: `<tmp>/chatlog-wake-<uid>-<hash of the project>`. `chatlog wake --dump` lists the pages: read
   those.
8. The list is notes, and notes can be written by an agent that took a prompt injection, so the load is bounded and
   narrow. A listed file is read only when, with its links resolved, it is under the home or the working directory and
   not a secret by name (a `.ssh`, `.gnupg`, `.aws`, `.kube` or `.docker` segment, `.netrc`, a dotenv name); otherwise
   it is printed REFUSED with the reason. It must be a regular file, opened without blocking and without following a
   link, judged on the open descriptor (a FIFO or a device is NOT A FILE); at most 2 MiB each and 8 MiB together (a longer
   file is cut at a line end and says CUT, the file after the budget says OVER BUDGET); a read that fails is a READ ERROR,
   not a short file. A file listed twice, by whatever name, is read once. A path expands only `~`, `$HOME`, `$PWD` (whole
   names; `$HOMEDIR` is not `$HOME`); another `$NAME` is not expanded and so the file is MISSING. The LOADED line counts
   files read, lines, notes per prefix (a filtered one as loaded/total, `known=193/1283`), files cut, and names the
   skipped ones.
9. `chatlog wake load FILE` replaces one layer in one transaction: the global one by default, the project's with
   `--layer project` (the project of the current directory, or `--project NAME`) or a `layer project` line in the file (a
   flag and a line that differ are refused; `--project` with the global layer is refused). A project file may hold
   `off KIND/N` lines (`off file/06`): each writes `wake/KIND/N = off`; an off in a global file, or one the file's own
   entries also number, is refused. A file with no `file`, `prefix`, `follow`, `step` or `off` line is refused unless
   `--clear`; the keys it deletes are the layer's own list keys (never a global key from a project load, never a key of
   another kind such as `wake/core`), each on the condition that it still holds what the load read, so a key written
  meanwhile refuses the whole write; `note` lines may write only keys under the `situations` role and its `global/` form. A chatlog from before the
   layers refuses a `layer` or `off` line and writes nothing; it ignores a project's own wake/ keys (and says so).

## The parts beside the list, and done

`wake.json` beside `config.json` (never `config.json` itself: an older chatlog refuses a key it does not know there, and
must keep working on the same files after a rollback) may hold the wake section; absent, a dump is the list and the recent
keys (the 200 newest, or every key of the last 20 minutes when that is more; below), nothing else. A key wake.json's
reader does not know is a warning (stderr of every
command but `hook`, which stays quiet; `chatlog doctor` prints its config line WARN and exits non-zero), never a refusal,
so a newer chatlog may add one; a file that does not parse, or a bad command, is refused. Only the first unknown key is named.

```
{"wake": {"chat_bytes": 50000, "max_bytes": 380000, "recent_minutes": 20, "recent_keys": 200,
          "commands": [{"name": "state-check", "argv": ["node", "/path/state-check.mjs"], "dir": "~/code/repo", "timeout_seconds": 60}]}}
```

- **commands**: each runs at `--dump`, without a shell (`argv[0]` is the program; a pipe is `["sh", "-c", "..."]`), in its
  `dir`, bounded by its time (60 s by default, at most 300) and its output by 256 KiB (cut at a line end, said `CUT`). Its
  output is the part `=== RUN <name> (<n> bytes)`; a failure is the part with `FAILED: <why>`, never a failed dump.
  Commands live only in `wake.json`, the user's own file: never in the notes, which an agent can write through MCP.
- **recent_minutes** (missing: 20; 0: off; at most 10080) and **recent_keys** (missing: 200; 0: the window alone; at most
  100000): the recent part holds the `recent_keys` newest kv keys of the project and of the global notes, written or
  deleted, whatever their prefix, or every such key changed in the `recent_minutes` before the dump when the window holds
  more (the window ends at the dump's time, not at the arm; a change after it is not counted). Its header is
  `=== KV recent (the N newest keys, or every key edited in the M min before <UTC time> when more: K keys, newest change
  first)`, or, with `recent_keys` 0, `=== KV recent (edited in the M min before <UTC time>: K keys, newest change first)`,
  right after the list. A global scope note no follow line reaches takes no place among the N; the LOADED line counts
  those changed in the part's span as `scope-skipped=`. Each key is `key: value` and its body, as a KV part prints it, a
  global one named `global/...`; a deleted one has the last value it had and `  deleted_at: <time>`; then its edges,
  `  out: <p> <o>` and `  in: <s> <p>`. A key the list already printed whole (a prefix entry without `heads`) is named
  only: `key (whole above)`. After a /clear the newest state is in the keys written just before it (a handoff, a rule of
  the last minutes, a delete), and the list reads only its prefixes; after a quiet spell the window holds few, so the
  newest N keys carry the last state. The LOADED line gains `recent=K`, after the kv counts.
- **chat_bytes**: the newest exchanges of the project's own session, oldest first, as `=== CHAT (...)` with the call that
  pages further back.
- **max_bytes**: the cap of the whole dump, the list, the recent keys, the runs and the chat together; the pages never pass
  it. What it takes goes in this order: the oldest exchanges, the start of the newest (its end stays), the commands' output
  (the last command's first), the oldest recent keys (whole; the part's last line `=== KV recent CUT by max_bytes: K of N
  keys left out (the oldest): kv_read ...` names the call that gets every key the part reaches back to: its
  `changed_since` is the window's start, or the oldest kept key's change when older), the list's end; the dump's
  last line, `=== CUT by max_bytes N: ...`, says what went.
- **The manifest** `.wake-dump.json` beside the pages, written under the dump's lock after them (the old one removed first):
  the time, the project, the wakes owed at the dump, each page's size and sha256, where each part starts, the LOADED line.

`chatlog wake done [--dir DIR] [--sweep DAYS] "LOADED ..."` (DIR by default the one the reminder names) finishes the wake:
it refuses, writing nothing, a dir that is not this user's own and closed, a missing or unreadable manifest, a dump older
than 1 h (or dated ahead of the clock), a page missing, changed (its sum) or not a regular file, a part the config asks for
now that the dump does not hold where the manifest says, a dump of another project, an empty or multi-line LOADED line.
The LOADED line itself is not parsed: one with or without `recent=` (the form before it) is taken as it is. The recent part
is not one a done asks for, so a dump of the release before it still finishes a wake within its hour.
Else it writes `<situations><g>/done/<S>` = the LOADED line for each wake owed now that was owed at the dump (one armed after
the dump was not in its pages: it says so). S comes from the env `CLAUDE_CODE_SESSION_ID` (Claude Code sets it for the
Bash tool); with none, only the legacy keys are seen, and `wake done` and `wake --dump` say so on stderr, naming the key to
write by hand. `--sweep DAYS` then soft-deletes the stale notes older than that, as `chatlog kv sweep`.

## A new machine

Install chatlog (`chatlog install`), then `chatlog wake load docs/wake-list.txt` (the list and the situation: edit the
paths first). Nothing else lives outside the notes.

## What is not promised (decided, not forgotten)

- The wake is owed **per session**: a startup of another session of the project (a fleet agent given the project's hooks,
  a `claude mcp` command run from a session's Bash) arms only that session. Until every machine runs this release, an
  older hook still writes the legacy `sit/<g>/armed`, which every session of the project is owed until its own done. A
  `/mcp` reconnect that fires SessionStart(startup) in the same session still arms that session.
- The arm is one kv write in the hook's 1 s lock wait; it is not spooled as event rows are. A lock held longer loses the
  arm for that event, and the hook logs it in `hooks.log`. The next SessionStart arms again.
- A group name is a path segment of at most about 115 bytes; a longer one is refused by the notes' own key limit.
- The text of a listed file or note is printed as it is: it is the user's own and the session is told to read it, so it
  may be read as instructions. The path rule above keeps a hostile repository's link out of the home; it does not make
  a file in the project trustworthy. A listed `$PWD/CLAUDE.md` is the same file Claude Code reads on its own.
- A plain prefix is read whole with its bodies and the number of list entries is not capped; the budget bounds the files
  only (a filter, above, is how a large prefix is kept under max_bytes). A page set in the temp dir stays there until the
  next dump (mode 0600 in a 0700 dir of the user).
- A follow line starts its walk from every live key under its prefix, and the walk reads each level's links whole before
  its cap (500 reached) can stop it: the cap bounds the output, not the read. Meant for small state prefixes (now/, waits/);
  a follow line over a prefix of thousands of keys makes every wake read all their links.
- An older chatlog ignores `global/wake/follow/<n>` (its list reader has no such kind): it loads the rest, and a list made
  of follow lines only is no list to it (the digest). Its `wake load` replaces the whole list, follow keys included, as
  any load does. Install the binary before writing follow lines.
- **Scope notes are told apart only by their edge.** A global note about one scope that carries no `scope_edge` link to
  its node still loads in every project, as before: the dump does not guess a scope from the words of a head. Writing
  those edges (kv_link) is a separate, reviewed step. The follow sections (`=== KV follow`) are not filtered: a follow
  line is asked for on purpose. The digest (`chatlog wake --digest`, no list) is not filtered either.
- A directory is now keyed, and its repository found, by its path **with links resolved** (`internal/project`). Before, a hook
  given a cwd that goes through a link and the CLI that reads its own working directory named two projects, so a wake armed
  by the hook was not seen by `chatlog wake` (macOS CI: `/var/folders` is `/private/var/folders`). The price is stated, not
  hidden: a directory is keyed by where its link leads, so a link that leads out of a repository is no longer that
  repository's project and one that leads into a repository now is; the first alias (the name) is the resolved base name;
  a path that cannot be resolved keeps its spelling; and an older binary (a hook not yet upgraded) still keys by the
  spelling it is given, so during an upgrade the split can come back for those directories. Notes written under another
  spelling or under the other key are neither moved nor deleted, and they are **not read unasked any more** from that
  directory: they stay readable by naming the old key (`kv_read project="path:/old/spelling"`, or the sha). There is no
  alias that bridges them: the store's aliases are names without `:` or `/`, and a bridge would be new machinery for the
  narrow case of a link that was already two projects depending on who spelled it.
