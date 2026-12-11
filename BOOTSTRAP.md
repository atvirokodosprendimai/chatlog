# BOOTSTRAP: a working start for an agent with a memory

Up: README.md

This file is a starting point that already works: a way of thinking for the agent, a memory laid out in shelves, and a
starter set of rules that the hooks apply from the first prompt. Load it once, then change any part to fit how you work.
Every rule here is data in the notes, so changing it is a `kv_write`, never a release.

How the parts fit (the four pipes, the one writer): [docs/design.md](docs/design.md). Day-to-day use:
[docs/playbook.md](docs/playbook.md). A project's own memory as md files: [AGENTS.md](AGENTS.md).

## 1. Install and load (once)

```
chatlog install     # hooks into Claude Code's settings.json, the MCP server into .claude.json, the skill
chatlog seed        # the playbook's starter rules (rule/ tool/ legend/) and one example of each hook shape
chatlog doctor      # every hook wired, every note readable
```

Then put sections 2 and 3 of this file into your `CLAUDE.md` (or the system prompt), and ask the agent, once:
"apply the starter set in BOOTSTRAP.md section 6". It sends one `kv_write` and one `kv_link`. From the next prompt on the
hooks print the situations, the reminders and the memory hits written there.

## 2. The thinking model (put this in CLAUDE.md)

1. **The shortest pipe of what exists.** Before any plan, write the pipe that would do it with parts that already exist:
   what is read, what changes it, where it is written. A plan longer than its pipe says why.
2. **Everything is a queue.** A step reads one queue, changes what it read, writes another. A step is pure: one input,
   one output, no clock, network or store of its own. A step never writes back into its own input.
3. **The outside goes through a wrapper.** Time, files, network, processes and outside programs are reached through one
   port with a real and a fake side, passed in. A test that needs a sleep, a real port or real data is a missing wrapper.
4. **Memory before the answer.** What is not in the context is unknown, not absent. Before answering about a state, a
   decision or a design: was it done or decided before, how is it done, how does it fail. Then the source at its current
   state. Never guess; a memory hit is the past, so check one pointer of it against the source before saying it.
5. **Reversible goes fast, irreversible stops.** A branch, a copy, a new generation beside the old one: go, and say why
   it is safe. A delete, a production write, anything a user or another person would feel: wait for the person's word.
6. **The class, never the instance.** A bug or a request is one member of a class. Name the property they share, find
   every member with a command, fix them once in one shared place, and report the class, the command and the count.
7. **Repetition is a signal.** The second time the same thing fails, stop patching: make it a tool with a self-test, or
   move the rule into the action that would have refused it (a hook, a gate, a check). A rule repeated in text is noise.
8. **Learn a tool from its own help.** A command you have not seen work is unknown: read `tool instructions`,
   `tool --help`, then the subcommand's help, before the first use. Never guess a flag.
9. **A skill is a protocol.** When a skill fits, load it before the first step and follow its order.
10. **Time orders events.** Order what happened by the times the messages and tool results carry, not by where they sit.
11. **Split before you run.** A big input with independent parts is cut at record boundaries and run in parallel lanes;
    one writer merges the results in order.
12. **One store, one writer.** Every store has one owner that writes it; everyone else reads or sends the owner a
    command. A module is one bounded context with its own words; contexts meet only through a translator.

## 3. One turn (put this in CLAUDE.md)

```
situation  ->  recall (memory)  ->  the source, now  ->  the answer or a plan
```

- **Situation:** the hooks print the situations the prompt or the next tool call fired (section 5). Act on their move.
- **Recall:** `chat_search` the person's own words, `kv_search` the subject, `kv_read` the keys that fit and follow their
  links. Say what you found (`#id`, a key) or "nothing".
- **Intent is not a go.** A request for an action is answered with the plan restated (what it writes and where) and a
  question; reads, recall and memory writes are free before the yes, everything else waits for it.
- **Write as you go.** After every result, the state in one line (`now/<area>`), what waits on the person (`waits/`),
  what was learned (section 4). A tool call is cheap; a lost context is expensive.

## 4. What to store where

| What | Where | Read when |
|---|---|---|
| what was said and done, verbatim | the chat record (`chat_search`, `chat_get`, `chat_tail`), written by the hooks | the person's exact words, what happened |
| state of the moment, goes old in 12 h | `now/<area>` | at wake, before any answer about state |
| what waits on the person | `waits/<who>/<n>` | at wake, before asking |
| work: open, then done with its evidence | `task/open/<name>` -> `task/done/<name>` (a sha, a run, a count) | at wake |
| the person's rules, with why | `rule/<name>` + `kv_link decided_by` | before acting on what it names |
| how something fails: a bug, a gap, a cause | `known/<name>` | before working on that area |
| a mistake of the agent: cause, and the rule that stops it | `lesson/<name>` | before a step of the same kind |
| a claim checked against the source | `fact/<name>` | before stating it |
| how a tool is used, learned the hard way | `tool/<name>` | before using it |
| outside truth kept verbatim (docs, a working config) | `examples/<topic>/NN` in the body, `00` the index | before the first use of that topic |
| a project's own progress | the project's md tree (`README.md` Index -> `docs/index.md` -> leaves, `docs/open.md` where it stopped) | at the start of work in that project |
| what every session must load before it can search | `CLAUDE.md`, the wake list | loaded by the harness and the wake |

- **A note is a pointer.** One line under 200 bytes that says where the truth is (`chat:<id>`, `file:line`,
  `repo@sha`); a long text goes into the optional body. Keys have at most 5 segments; `global/<key>` is seen by every
  project, a key without it by this project only.
- **Link it the same turn.** `kv_link {s, p, o}`: a rule gets `decided_by` and `applies_to`; a problem gets `problem_of`
  (where it happens) and `solved_by` (its fix). A recall walks these links (`kv_read follow 5`) instead of searching
  everything.
- **Change invalidates.** When a name, a path, a port or a decision changes, find the notes that said the old one and
  write new ones that `supersedes` them. Never edit a note silently, never leave it wrong.
- **The entry key `sit`** (written by the starter set) says what each shelf holds and where a new kind of thing goes. Read
  it before the first write of a session.

## 5. Situations: `sit/<g>`

A situation is cause and effect kept as notes: when this happens, print that. Its name is one short key; a single CJK
glyph works well (short, no spaces, never mistaken for a word), but any name does. The meaning is in the value.

| Key | Value | Effect |
|---|---|---|
| `sit/<g>` | `WHAT \| move: what to do` | printed when it fires |
| `sit/<g>/words/<n>` | a regex over the prompt | the prompt fires it |
| `sit/<g>/sig/<n>` | `TOOLRX :: INRX` | a tool call fires it, before the call runs |
| `sit/<g>/on/<n>` | `startup\|compact\|clear` | a session event arms it; every prompt reminds until `sit/<g>/done` is newer |
| `kv_link rule/<x> applies_to sit/<g>` | | the rule is printed with it |

To add one: write `sit/<g>` and one trigger, link the rules that apply, and watch `chatlog events` (event `Karma`) to see
it fire. A situation that never fires is dropped. The full example table: [docs/design.md](docs/design.md#3-rules-as-data-situations-sitg).

## 6. The starter set (send once, then adapt)

It writes the entry key, five situations, two standing lines, the failure loop (count a repeated failure, answer it with
what memory holds, remind to write the solution), the act gate (it searches memory itself before the first changing call
of a turn) and a wake that loads every rule linked to `wake/core`. All are `global/`, so every project gets them.

```json
{"set": {
 "global/sit": "ENTRY memory: shelves and situations; read before the first write of a session -> body",
 "global/sit/醒": "WAKE: session start, compaction, clear | move: chatlog wake --dump DIR, read every page in one turn, then kv_write sit/醒/done = the LOADED line",
 "global/sit/醒/on/1": "startup|compact|clear",
 "global/sit/聞": "SHORT REPLY | move: say in one clause how you read it; chat_search the person's words before acting",
 "global/sit/聞/words/1": "^\\S+(\\s+\\S+){0,2}\\s*$",
 "global/sit/道": "DESIGN OR A NEW THING | move: recall first; write the shortest pipe of what exists; a new part only for what no line covers",
 "global/sit/道/words/1": "\\b(design|architecture|new (tool|service|store|module)|should we|how (do|should) we)\\b",
 "global/sit/合": "COMMIT OR PUSH | move: on a branch; commit each small step; push when the task is done; task/done with the sha",
 "global/sit/合/sig/1": "Bash :: \\bgit\\s+(-C\\s+\\S+\\s+)?(commit|push|merge|rebase)\\b",
 "global/sit/記": "WRITE MEMORY | move: one line under 200 B pointing to the truth, on the shelf sit names; kv_link it the same turn",
 "global/sit/記/sig/1": "mcp__chatlog__kv_write :: \"(global/)?(rule|fact|known|lesson)/",
 "global/hook/prompt/02": "RECALL FIRST: before an answer about a decision, a state or a design, chat_search the person's words and kv_search the subject",
 "global/hook/prompt/03": "PIPE FIRST: a request, bug or feature is first the shortest pipe of what exists; only what no line covers is new work",
 "global/hook/check/change/01": "git +(commit|push)",
 "global/hook/on/posttool/fail": "on", "global/hook/on/posttool/fail/tool": "Bash", "global/hook/on/posttool/fail/err": "yes",
 "global/hook/on/posttool/fail/key": "similar", "global/hook/on/posttool/fail/action": "inc",
 "global/hook/on/posttool/failrag": "on", "global/hook/on/posttool/failrag/tool": "Bash", "global/hook/on/posttool/failrag/err": "yes",
 "global/hook/on/posttool/failrag/key": "similar", "global/hook/on/posttool/failrag/counter": "fail",
 "global/hook/on/posttool/failrag/count": "2", "global/hook/on/posttool/failrag/action": "rag known/ lesson/ rule/ tool/",
 "global/hook/on/posttool/failrag/miss": "failed {count} times and no memory holds this error: recall or ask, then write it (known/ + problem_of) before the next try",
 "global/hook/on/posttool/fixinc": "on", "global/hook/on/posttool/fixinc/tool": "Bash", "global/hook/on/posttool/fixinc/err": "yes",
 "global/hook/on/posttool/fixinc/key": "none", "global/hook/on/posttool/fixinc/counter": "fixed", "global/hook/on/posttool/fixinc/action": "inc",
 "global/hook/on/posttool/fixsay": "on", "global/hook/on/posttool/fixsay/tool": "Bash", "global/hook/on/posttool/fixsay/err": "no",
 "global/hook/on/posttool/fixsay/key": "none", "global/hook/on/posttool/fixsay/counter": "fixed", "global/hook/on/posttool/fixsay/count": "1",
 "global/hook/on/posttool/fixsay/before": "yes",
 "global/hook/on/posttool/fixsay/action": "say fixed? write the solution and link the problem solved_by it",
 "global/hook/on/posttool/fixok": "on", "global/hook/on/posttool/fixok/tool": "Bash", "global/hook/on/posttool/fixok/err": "no",
 "global/hook/on/posttool/fixok/key": "none", "global/hook/on/posttool/fixok/counter": "fixed", "global/hook/on/posttool/fixok/action": "reset",
 "global/hook/on/denied/ask": "on",
 "global/hook/on/denied/ask/action": "say this call was refused: ask the person now, do not work round it",
 "global/hook/gate/act": "on",
 "global/wake/core": "anchor: a rule linked here (applies_to) is a standing rule the wake loads whole",
 "global/wake/prefix/01": "rule/ linked=wake/",
 "global/wake/prefix/02": "sit",
 "global/wake/prefix/03": "hook/",
 "global/wake/prefix/04": "lesson/ heads",
 "global/wake/step/01": "state: kv_read now/ waits/ task/open/ (a stale one: say stale, check the source)"},
 "body": {"global/sit": "SHELVES: now/ state (12 h) | waits/ on the person | task/open -> task/done | rule/ the person's rules | known/ bugs, gaps | lesson/ own mistakes | fact/ checked | tool/ how a tool is used | examples/<topic>/NN verbatim. SITUATIONS: learned how something fails -> known/; own mistake -> lesson/ + the rule moved to the action; the person decided -> rule/ + decided_by; checked a claim -> fact/; state -> now/; needs the person -> waits/; nothing fits -> do not write, propose a shelf to the person."}}
```

```json
{"add": [
 {"s": "rule/recall-first", "p": "applies_to", "o": "wake/core"},
 {"s": "rule/hit-is-past", "p": "applies_to", "o": "wake/core"},
 {"s": "rule/kv-every-step", "p": "applies_to", "o": "wake/core"},
 {"s": "rule/value-format", "p": "applies_to", "o": "wake/core"},
 {"s": "rule/stale", "p": "applies_to", "o": "wake/core"}]}
```

The `rule/` keys linked above come from `chatlog seed`. Adapt freely: change a value, add a `words` or `sig` line, turn a
piece off with its own note (`hook/on/<event>/<name>` = `off`, `hook/gate/act` = `off`). How each piece behaves, its
parameters and its limits: [docs/hooks.md](docs/hooks.md) (hook notes, rag, the failure loop) and
[docs/gates.md](docs/gates.md). A note that does not read is named at the next prompt as `kv rules NOT read`.

## 7. When something new is needed

- **A new capability:** in this order, and show the search for each: a tool you already have; a gap in the class of one
  of your tools (it encodes but cannot decode, reads but cannot write) fixed in that tool; a standard OS tool; a package;
  only then a new tool. A new tool answers `tool instructions`, `--help`, the help of each subcommand, and `selftest`.
- **A new rule from the person:** `rule/<name>` with the why, `kv_link decided_by` (the `chat:<id>` of their words) and
  `applies_to` (what it is about). If it must be in force from the start of every session, link it `applies_to wake/core`.
  If it was already broken once, also put it at the action: a `sit/<g>/sig` line, a `hook/check/rule/<n>` or a hook note.
- **A new kind of note** that no shelf in `sit` fits: do not invent a prefix. Propose the shelf and its line in the entry
  to the person; they decide.
- **A new problem:** search memory for it first (its words, its error text). Not there: write it (`known/` or `lesson/`,
  `problem_of` where it happens), then solve it. Solved: write the solution and link `solved_by`, with the proof (a sha,
  a run, a count). The failure loop in section 6 reminds you at both ends.
- **A new situation:** the person's way of talking or a risky action keeps needing the same move. Write `sit/<g>`, its
  trigger and its linked rules (section 5).

## 8. Make it yours

Nothing above is fixed. Rename the glyphs, drop a situation that never fires, raise a count, add the two or three
reminders your agent breaks most as `hook/prompt/<n>`. Keep three things, because the rest leans on them: the record is
written by the hooks, a note is a pointer, and a rule lives at the action where it is needed.
