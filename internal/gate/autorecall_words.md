# act gate autorecall: the gate does the recall itself (part E of PR "tunnel")

Up: ../../docs/gates.md

## Intent

Today the `act` gate refuses the first changing call of a turn (Agent, Task, Write, Edit, an `mrw write`, a `git
commit`/`push`) when the turn made no recall. The refusal wastes the call, and the next turn repeats it (seven times by
2026-12-11: no text reminder ever stopped it). New: when act would refuse for "no recall" and `autorecall` is on, the
gate does the recall itself, over the action's own text, and lets the call pass with one line in its context:

    memory (act gate recall): k1 k2 k3
    memory (act gate recall): none found for this action
    memory (act gate recall): not searched (<short reason>)

## Invariants

1. No gate note, no change: act is off until `hook/gate/act = on`; autorecall is a parameter of act, so with no act note
   nothing differs from before.
2. `hook/gate/act/autorecall = off` is today's refusal byte for byte (the same reason text, the same deny shape, the same
   closed tool row).
3. A value of autorecall that is neither on nor off (any case, spaces trimmed) is a bad note: act stays off and the key
   is named at the next prompt, as every other bad act parameter.
4. The gate package stays pure: it never searches. It says what to search (Decision.Recall); internal/hook searches
   through its ports (d.Store, d.Recall), its clock d.Now and its budget recallBudget.
5. A search that fails never refuses: the call passes, the line says `not searched (...)`, the error goes to the hook log.
6. The answer is the PreToolUse shape the hook already prints for a reminder: `hookSpecificOutput` with `hookEventName`
   and `additionalContext`, and NO `permissionDecision`. Not `allow`: `allow` would skip Claude Code's own permission
   prompt for the call, and the gate must only stop refusing, never grant more than the call had.

## The promise (what a caller may believe on success)

- With act on and autorecall on (its default), an acting call with no recall in its turn is never refused by act; its
  context holds exactly one line starting `memory (act gate recall): `.
- Within one turn the search runs at most once per actor: the first acting call searches, every later acting call of the
  same turn passes without a search and without a line.
- A scout agent's start is a recall for act, also when `agents` does not list scout (the call itself, not only an
  earlier one).
- When act is on, the turn's first lookup that act counts as a recall (by act's `recall` pattern) is free for `look` and
  `lookmcp`: not counted, no reminder, never refused; the lookups after it are counted from 1.

## The mark: why "an earlier acting call in the turn" and no new row

The gate reads the turn from the actor's transcript; the injected line is not a tool call, so the transcript does not
show a recall. The smallest durable mark is the transcript itself: with autorecall on, act never refuses for "no recall",
so an earlier acting call in the same turn (another tool_use id than this call's) means act already met this turn and ran
its search (or the turn had a recall). Nothing new is written. A hook event row was the other choice: it needs the turn's
start time compared with the hook clock (know.Turn holds no time: the turn would need a new field in package know, read
by another clock), and a per-actor key for a subagent's turn (its turn is its own transcript, the row is the session's).
The transcript is already per actor and per turn.

## DEFERRED on purpose

- An earlier acting call that the wake gate refused (wake runs before act) also counts as the mark: the next acting call
  of that turn is not searched. Rare (a wake owed and an act on, in the same turn) and it only costs one search line.
- The hook notes' deny (`hook/on/...` action deny) still passes only after a recall in the transcript: the autorecall
  line does not satisfy it (internal/hookon is another agent's).
- The autorecall is not recorded as a row (the line is not stored either): the hook log has its errors only.
- The word half: hookon.WordScore over a long action text (Agent prompts) rarely reaches minscore 0.70 (the terms held
  over at most 64 terms); the meaning half carries most hits there. Same scale as the rags; not retuned here.

## The text searched (Decision.Recall)

- Agent, Task: `description`, a newline, `prompt` (each only when not empty).
- Bash: the command.
- Any other tool: the path fields `file_path`, `notebook_path`, `path`, then the content fields `content`, `new_string`,
  `new_source`, `plan`, then each `edits[].new_string`, each non-empty one on its own line. None of them: the input's
  compact JSON (know.ToolText): an `mcp__*__mrw_write` call's fields are not known here. An input with no text at all
  (none sent): the tool's name, so Decision.Recall is never "" for an acting call that act lets pass with no recall
  (found by TestEachGateSetOffAnswersNothing: an Edit with no input passed in silence).
- The hook cuts it to hookon.MaxQuery (2000) bytes on a rune boundary (tei.Clip): the description comes first, so it is
  always kept.

## The code in plain English

### gate.go

- defaults[act] gains `autorecall: on`.
- Parse, case act: read `autorecall`, lower-cased and trimmed; `on` sets ActGate.AutoRecall true, `off` false; anything
  else appends `hook/gate/act/autorecall` to bad (so the gate stays off).
- Decision gains `Recall string`: the text the hook searches; set only by act when autorecall is on; "" otherwise.
- ActGate.check returns (deny, recall):
  - no turn read, or the prompt matches skip, or the call is not acting: ("", "").
  - the turn recalled (a recall tool or a scout agent among its uses): ("", "").
  - the call itself starts an agent whose type is in Scouts: ("", "").
  - autorecall off: (today's reason, "").
  - autorecall on: for each use of the turn whose id is "" or not this call's id: if it is acting, ("", "") (searched
    already this turn). After the loop: ("", actionText(tool, input)).
- PreToolUse: act's deny wins as before; else its recall goes to Decision.Recall and the look gates still run.
- PreToolUse passes the look gates `free`: act's Recall pattern when act is on, nil when off.
- LookGate.check(in, free): `taken` starts false. A lookup matches free (a whole tool name) and is the free one when
  taken is false; it sets taken. k counts, over the uses whose id is "" or not this call's, each lookup that is not the
  free one. Then this call: when it is the free one, ("", ""); else k = k + 1 and the old comparison with n runs.

### internal/hook/gate.go

- preGates: after g.PreToolUse, when Decision.Recall is not "": line, err := d.actRecall(ctx, in, Recall); the error is
  added to the others (the log); Context = line, then a newline and the old Context when it is not "".
- actRecall: q = tei.Clip(text, hookon.MaxQuery); project = d.project(in); prefixes known/ lesson/ rule/ tool/.
  - when store.Terms(q) is not empty: for each prefix, KVFind{project, q, prefix, ragLimit}; an error: one log error
    and one reason "words: <err>", that prefix skipped; else answered, each note found scored hookon.WordScore(q, key,
    value).
  - when d.Recall is not nil and q has a non-space: a context with recallBudget; d.Recall(project, q, ragLimitPrefixed);
    an error: one log error (with the ms by d.Now) and the reason "meaning: <err>"; else answered, each hit scored
    hookon.Score32.
  - not answered: `not searched (` + the first reason cut to 100 bytes, or `no words in the action` when no search ran
    and none failed + `)`.
  - answered: keys = hookon.Pick(found, prefixes, hookon.DefaultMinScore) (at most hookon.MaxRag); none: `none found for
    this action`; else the keys joined by one space.
- hook.go: unchanged: a Decision with Context and no Deny is printed as `hookSpecificOutput` {hookEventName,
  additionalContext}.

## The act / lookmcp contradiction, found in the code

act's refusal says "chat_search the user's own words and kv_search the subject"; lookmcp counts chat_search, chat_get
and kv_search as lookups by hand. At or over `high` (30 %) of the context lookmcp's N is `nhigh` = 1: the chat_search act
demanded is lookup #1 (a reminder), and the kv_search act's own message asked for next is #2: REFUSED. Under 30 % the two
recalls act asks for take two of lookmcp's three. The change: the first lookup that act counts as its recall is free for
look/lookmcp when act is on. So act's demand never costs a lookup, and lookmcp still counts every lookup after it.
