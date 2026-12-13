# BOOTSTRAP: a working start for an agent with a memory

Up: README.md

This file is a starting point that already works: a way of thinking for the agent, a memory laid out in shelves, and a
starter set of rules that the hooks apply from the first prompt. Load it once, then change any part to fit how you work.
Every rule here is data in the notes, so changing it is a `kv_write`, never a release.

How the parts fit (the four pipes, the one writer): [docs/design.md](docs/design.md). How chatlog learns your own shelf
names and texts (roles as `global/system/<role>` notes, texts as `global/system/text/<name>`, written with `kv_write`): [docs/system.md](docs/system.md). The working rules by topic:
[docs/principles.md](docs/principles.md). Day-to-day use: [docs/playbook.md](docs/playbook.md). A project's own memory
as md files: [AGENTS.md](AGENTS.md).

## 1. Install and load (once)

```
chatlog install     # hooks into Claude Code's settings.json, the MCP server into .claude.json, the skill
chatlog seed        # the playbook's starter rules (rule/ tool/ legend/) and one example of each hook shape
chatlog doctor      # every hook wired, every note readable
```

Then put sections 2 and 3 of this file into your `CLAUDE.md` (or the system prompt), and ask the agent, once:
"apply the starter set in BOOTSTRAP.md section 7". It sends two `kv_write` calls (the roles, then the notes) and one
`kv_link`. From the next prompt on the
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
| the node of a named project: its sources, decisions, open work | `island/<name>` | first, for any question that names that project |
| a shared number taken by one agent only | `claim/<name>` (written with `if_absent`) | before handing out a number |
| how to read the notes: marks, pointers, shelves | `legend/<name>` | when a mark or a pointer form is unclear |
| a project's own progress | the project's md tree (`README.md` Index -> `docs/index.md` -> leaves, `docs/open.md` where it stopped) | at the start of work in that project |
| what every session must load before it can search | `CLAUDE.md`, the wake list | loaded by the harness and the wake |

The entry key `sit` (written by the starter set) says what each shelf holds and where a new kind of thing goes. Read it
before the first write of a session.
The entry key `sit` is a convention, not a role: the prefix that holds the situations is a role (default `situation/`),
the entry key is not, so renaming the prefix keeps the entry key. Before proposing or redoing something, read the
done-or-decided shelves first (`task/done/`, `rule/`, `known/`, `lesson/`): it may already be done or decided.

### 4.1 How a note is written

- **A note is a pointer.** The value is one line under 200 bytes: the gist, where the truth is (`chat:<id>`, `file:line`,
  `repo@sha`, a URL) and when. The payload stays in the chat record, the code or the file; a long text goes into the
  optional body behind that line, and only the line is searched.
- **Write as it happens.** After every result, decision, agent start or end: one `kv_write` in the same turn. Writing a
  note is not recall: before an answer, search first.
- **Say who says it.** The person's decision is quoted as theirs; your own conclusion is marked as a claim until one
  pointer of it is checked; a fact generated from a source holds until that source changes.
- **A lesson has three parts:** what not to do, why, and what to do instead, plus where the rule now lives (a gate, a
  check, a hook, or "note only").
- **Times come from the clock**, never from a guess or an earlier message.
- **One writable memory.** Older stores become read-only archives that are searched only on request; a note is promoted
  out of an archive only after it is checked again.

### 4.2 How keys are organised

- **The prefix is the shelf** (`now/`, `waits/`, `task/`, `rule/`, `known/`, `lesson/`, `fact/`, `tool/`, `examples/`,
  `island/`, `claim/`, `legend/`);
  keys have at most 5 segments. State goes on a shelf that goes old (12 h); lasting knowledge (a cause, a behaviour, a
  measurement with what it measured) goes on one that never does. Any key may carry its own `expires`.
- **Global or project.** `global/<key>` is seen by every project, a key without it by this project only, and the
  project's own key wins over a global one of the same name. Shared know-how goes global; one project's specifics stay in
  that project. Before calling a note absent, look in every project (`project="*"`).
- **A project's progress is not in the notes.** It lives in the project's md tree: a root `README.md` Index, then
  `docs/index.md` header lines, then leaf files, with `docs/open.md` saying where work stopped. The notes keep a pointer.
- **Queues and steps are keys.** A task is `task/open/<name>` moved to `task/done/<name>` with its proof in one write; a
  multi-step task is one key per step with a checkbox value; a shared number is claimed with `if_absent`, so two agents
  never take the same one.
- **Examples are a shelf:** `examples/<topic>/NN` holds outside truth verbatim (docs, a working config), `00` is the topic
  index saying what it is and when to read it.

### 4.3 How connections are made

- **Links, not arrows in text.** `kv_link {s, p, o}` with a typed predicate: `decided_by`, `applies_to`, `affects`,
  `blocked_by`, `problem_of`, `solved_by` (`fixed_by` is its older name and reads the same), `supersedes`, `uses`,
  `see_also` (the weakest: use it only when nothing
  stronger fits). Never write "-> other key" inside a value.
- **Two or three exact links per note**, each one a later recall would follow: a rule gets `decided_by` (the person's
  words) and `applies_to` (what it governs); a problem gets `problem_of` (where it happens) and `solved_by` (its fix).
  A link added only to reach a count is noise.
- **Say who stated the link** (`by`: the person, your own inference, or read from a source). The person's link beats the
  rest; yours is checked before use.
- **Recall walks the graph.** One or two good search hits are a door; from there `kv_read follow 5` walks the links of the
  kinds the question needs (why: `decided_by` and `supersedes`; how it fails: `problem_of`; what depends on it: the reverse
  of `affects`), heads only past the first hop, until the answer is covered.
- **Another project's notes** are read through a `uses` link or a link with `o_project`, read-only, never by copying them.

### 4.4 Problems and solutions: a MUST

1. **Every problem is written at once**, whoever found it (you, the person, an agent, a failing command): a `known/` or
   `lesson/` note with `problem_of` linked to where it happens. An unwritten problem is solved again from scratch.
2. **Search before solving.** Its words, its error text, its class. Found with a `solved_by`: apply that solution and check
   one pointer of it against the source. Found without one: it is a known open problem; solve it.
3. **A problem seen again adds a sighting** to the same key, never a second key; the count is what makes it a class.
4. **Solved means linked:** write the solution (a rule, a tool, a commit) and link the problem `solved_by` it, with the
   proof (a sha, a run, a count). A solution with no problem is never found.
5. **The second failure stops the patching:** name the class, find every member with a command, and move the rule into the
   action (a tool with a self-test, a gate, a hook) the same turn.
6. **Count what is open.** Problems without `solved_by` are a number you can read, not a feeling; the starter set reminds
   at both ends (a repeated failure, and the success after it).

### 4.5 When something changes

When a name, a path, a port, a version or a decision changes, find every note and example that said the old one (its
reverse links, a search of the old name and value) and write new ones that `supersedes` them, in the same turn. The old
note stays as history. A change with no invalidation pass is half a change; a note found wrong on read is handled the same
way at once.

### 4.6 Your shelves are yours: roles

The shelves above are a suggestion. chatlog itself names none of them: it knows ROLES (the shelf of hook notes, the
situations, the prefixes whose notes go old, the shelves of lasting knowledge) and reads one note per role,
`global/system/<role> = <value>`. A role with no note reads a plain general default, so nothing breaks before you write one;
a list role such as `stale` or `knowledge` is off until you name your prefixes.

- See them: `kv_read prefixes ["global/system/"]`; a role you have not written reads its default. Roles are global: a
  project's own `system/` notes are not read.
- Set or move them: one `kv_write` of `global/system/<role>` keys, as many as you like in the one call (section 7 shows
  one). For a careful move, add `if_value` with the value you read, so a change made in between refuses the write.
- One holder per role (a key has one value); two single-prefix roles never share one prefix: a later role that names a
  taken prefix reads its own default instead.
- The texts chatlog shows (instructions, wake, gate and hook messages) are notes too, `global/system/text/<name>`: the
  body (else the value) is the text, and its `{name}` placeholders are filled with the value the hook or command has.
  No note: the plain default text.
- A role note changes only how chatlog reads; it moves none of your notes. The full table: [docs/system.md](docs/system.md).

## 5. Situations

A situation is cause and effect kept as notes: when this happens, print that. Its notes live under the prefix of the
role `situations` (default `situation/`; the starter set in section 7 names it `sit/`, as below). Its name is one short
key without spaces, a word such as `wake` or `commit`; the meaning is in the value.

| Key | Value | Effect |
|---|---|---|
| `sit/<g>` | `WHAT \| move: what to do` | printed when it fires |
| `sit/<g>/words/<n>` | a regex over the prompt | the prompt fires it |
| `sit/<g>/sig/<n>` | `TOOLRX :: INRX` | a tool call fires it, before the call runs |
| `sit/<g>/on/<n>` | `startup\|compact\|clear` | a session event arms it; every prompt reminds until `sit/<g>/done` is newer |
| `kv_link rule/<x> applies_to sit/<g>` | | the rule is printed with it |

To add one: write `sit/<g>` and one trigger, link the rules that apply, and watch `chatlog events` (event `Karma`) to see
it fire. A situation that never fires is dropped. The full example table: [docs/design.md](docs/design.md#3-rules-as-data-situations).

Situations worth having (the starter set writes the first five and the pipeline row; add the rest in your own words):

| Situation | Fires on | Move |
|---|---|---|
| wake | session start, compaction, clear | load the whole memory (every page, in parallel) before any work |
| short reply | a prompt of a few words | say how it was read; a one-letter reply is not a go-ahead |
| design or a new thing | design, architecture, "a new tool" | recall first; write the shortest pipe of what exists |
| commit, push | a git command that changes history | on a branch, small steps, proof with the done note |
| write memory | a write of a rule, fact, known or lesson note | short, pointer, on the right shelf, linked |
| ask first | a force push, a drop, a recursive delete | stop, say what it touches, wait for the person's word |
| broken thing | fix, bug, red test | a red test first, the smallest fix, then the full process |
| production | a command against a live system | read only; a write needs the person's word for that step |
| debug, slowness | slow, trace, benchmark | measure the parts first; one change, one measure |
| a system's data | a command opening another system's files | go through that system's own tool or API |
| repeated failure | the same error again with no note | say it, recall, write the problem before the next try |
| pipeline, ETL | etl, kiss, offline, pipeline | Q -> T -> Q: the shortest pipe of what exists first (KISS); a pure T tested offline In -> Out; nothing eats its own output |
| search index | index, mapping, tokenizer, search settings | read the store's examples note first, then touch the index |
| vectors | vector, embed, chunk, semantic search | read the store's examples note first; the SQLite chunks table stays the source of truth |

## 6. Rules at the action: hooks and gates

- **Put a rule where it is needed.** A rule repeated in text on every prompt becomes noise; the same rule attached to the
  tool call where it was forgotten arrives exactly when it matters.
- **Escalate in stages.** Mirror first (the check says what the last turn missed); a reminder that keeps being ignored
  becomes a gate that refuses the call. A gate earned by an ignored reminder has evidence behind it.
- **Block only what is irreversible** or needs a precondition; never deny a plain read.
- **Keep guards narrow and cheap**: match the action, not every mention of a word, print keys rather than payloads, and
  test a guard both ways (it refuses the bad case and passes the good one). A guard that fires on text that only names a
  thing teaches agents to route around it.
- **A guard is never dodged.** When one refuses, take the way out it names (read the note it asks for, ask the person);
  never encode or split words to get past it.
- **Wire both outcomes**: a hook that sees only successful calls leaves failed and denied ones unanswered; a denied call is
  a question for the person, asked at once.
- **Events, not polling**: a watcher is silent while all is well and wakes the session on a change or on silence.
- **Every guard is a note**, turned on and off by a `kv_write`, so a noisy one is switched off in seconds, never by editing
  code.

## 7. The starter set (send once, then adapt)

It writes the entry key, five situations, two standing lines, the failure loop (count a repeated failure, answer it with
what memory holds, remind to write the solution), the act gate (it searches memory itself before the first changing call
of a turn) and a wake that loads every rule linked to `wake/core`. All are `global/`, so every project gets them. Six notes
are written off, to turn on when you want them: `pendpush`, `denypush`, `toolrag`, `helpcut`, `cut` and `sleep`.

First the roles the rest leans on, as one `kv_write`:

```json
{"set": {
 "global/system/situations": "sit/",
 "global/system/stale": "now/ waits/ task/",
 "global/system/records": "task/done/",
 "global/system/knowledge": "rule/ known/ lesson/ fact/ tool/",
 "global/system/tools": "tool/",
 "global/system/lasting": "rule/ fact/ tool/"}}
```

The hook notes use the default of the role `hooks` (`hook/`) and the wake list the default of `wake` (`wake/`). Then the
notes, as a second `kv_write`:

```json
{"set": {
 "global/sit": "ENTRY memory: shelves and situations; read before the first write of a session -> body",
 "global/sit/wake": "WAKE: session start, compaction, clear | move: chatlog wake --dump DIR, read every page in one turn, then kv_write sit/wake/done = the LOADED line",
 "global/sit/wake/on/1": "startup|compact|clear",
 "global/sit/short": "SHORT REPLY | move: say in one clause how you read it; chat_search the person's words before acting",
 "global/sit/short/words/1": "^\\S+(\\s+\\S+){0,2}\\s*$",
 "global/sit/design": "DESIGN OR A NEW THING | move: recall first; write the shortest pipe of what exists; a new part only for what no line covers",
 "global/sit/design/words/1": "\\b(design|architecture|new (tool|service|store|module)|should we|how (do|should) we)\\b",
 "global/sit/commit": "COMMIT OR PUSH | move: on a branch; commit each small step; push when the task is done; task/done with the sha",
 "global/sit/commit/sig/1": "Bash :: \\bgit\\s+(-C\\s+\\S+\\s+)?(commit|push|merge|rebase)\\b",
 "global/sit/memory": "WRITE MEMORY | move: one line under 200 B pointing to the truth, on the shelf sit names; kv_link it the same turn",
 "global/sit/memory/sig/1": "mcp__chatlog__kv_write :: \"(global/)?(rule|fact|known|lesson)/",
 "global/sit/etl": "PIPELINE OR ETL | move: Q -> T -> Q, the shortest pipe of what exists first (KISS); a pure T tested offline In -> Out; nothing eats its own output",
 "global/sit/etl/words/1": "(?i)\\b(etl|kiss|offline|pipeline\\w*)\\b",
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
 "global/hook/on/posttool/pendpush": "off", "global/hook/on/posttool/pendpush/tool": "Bash", "global/hook/on/posttool/pendpush/err": "yes",
 "global/hook/on/posttool/pendpush/key": "none", "global/hook/on/posttool/pendpush/action": "push memo/pending",
 "global/hook/on/denied/denypush": "off", "global/hook/on/denied/denypush/tool": ".*", "global/hook/on/denied/denypush/key": "none",
 "global/hook/on/denied/denypush/action": "push memo/denied",
 "global/hook/on/pretool/toolrag": "off", "global/hook/on/pretool/toolrag/tool": "Bash",
 "global/hook/on/pretool/toolrag/in": "\\bpython3?\\s+(-c\\b|-\\s*<<)|\\bnode\\s+-e\\b|\\bperl\\s+-e\\b|\\bbash\\s+-c\\b|<<-?\\s*'?EOF\\b|\\bfor\\s+\\S+\\s+in\\s+.*;\\s*do\\b",
 "global/hook/on/pretool/toolrag/action": "rag tool/", "global/hook/on/pretool/toolrag/deny": "yes", "global/hook/on/pretool/toolrag/minscore": "0.70",
 "global/hook/on/pretool/helpcut": "off", "global/hook/on/pretool/helpcut/tool": "Bash",
 "global/hook/on/pretool/helpcut/in": "(instructions|--help|-h|skills)\\b[^|]*\\|\\s*(tail|head|grep|cut)\\b",
 "global/hook/on/pretool/helpcut/action": "deny the help is cut: write the whole help into a file and read that file",
 "global/hook/on/pretool/cut": "off", "global/hook/on/pretool/cut/tool": "Bash",
 "global/hook/on/pretool/cut/in": "(^|[|;&]\\s*)(tail|head)\\b", "global/hook/on/pretool/cut/notin": "^\\s*(timeout\\s+\\d+\\s+)?(ssh|\\S*ssh\\.sh)\\b",
 "global/hook/on/pretool/cut/action": "deny a cut output hides lines: send the output to a file and read it whole with the file reader (a remote pipeline over ssh is allowed)",
 "global/hook/on/pretool/sleep": "off", "global/hook/on/pretool/sleep/tool": "Bash", "global/hook/on/pretool/sleep/in": "(^|[;&|]\\s*)sleep\\b",
 "global/hook/on/pretool/sleep/action": "deny no sleep: run it in the background, or wait on the event",
 "global/hook/on/denied/ask": "on",
 "global/hook/on/denied/ask/action": "say this call was refused: ask the person now, do not work round it",
 "global/hook/gate/act": "on",
 "global/wake/core": "anchor: a rule linked here (applies_to) is a standing rule the wake loads whole",
 "global/wake/prefix/01": "rule/ linked=wake/",
 "global/wake/prefix/02": "hook/",
 "global/wake/prefix/03": "lesson/ heads",
 "global/wake/step/01": "entry: kv_read keys [\"sit\"] (the shelves and where each kind of note goes)",
 "global/wake/step/02": "state: kv_read now/ waits/ task/open/ (a stale one: say stale, check the source)"},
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
The failure push `pendpush` is written off. Turned on (`global/hook/on/posttool/pendpush` = `on`), each failed Bash call
becomes one item of the kv queue `memo/pending/<first 8 of the session id>` (time, tool, error head, input head, redacted),
which a memory scribe claims with `kv_queue claim` and marks done when filed: [docs/hooks.md](docs/hooks.md), "push PREFIX".
The denial push `denypush`, also written off, makes each auto-mode classifier denial one item of `memo/denied/<session8>`
(time, tool, the rule that refused it, reason head, command head), so the denials are a list of their own (`kv_queue ls`).
The tool check `toolrag` is written off too. Turned on, a Bash call shaped like an inline program or a shell loop is
searched against the tool notes (`tool/`) by its description and command, and refused with the fitting tool's key and
usage when one scores at least 0.70; reading that key lifts the refusal: [docs/hooks.md](docs/hooks.md), "rag at pretool, deny, intent".
The guards `helpcut`, `cut` and `sleep` are written off as well. Turned on, they refuse a tool's help piped into a cut, a
local `tail` or `head` (a pipeline run over ssh is let through by `notin`) and a `sleep`, until a recall in the turn:
[docs/hooks.md](docs/hooks.md), "notin".

## 8. When something new is needed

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
  a run, a count). The failure loop in section 7 reminds you at both ends.
- **A new situation:** the person's way of talking or a risky action keeps needing the same move. Write `sit/<g>`, its
  trigger and its linked rules (section 5).

## 9. Make it yours

Nothing above is fixed. Rename a situation, drop one that never fires, raise a count, add the two or three reminders your
agent breaks most as `hook/prompt/<n>`, move a shelf or reword a message with a `kv_write` of its `global/system/` note. Keep
three things, because the rest leans on them: the record is written by the hooks, a note is a pointer, and a
rule lives at the action where it is needed.
