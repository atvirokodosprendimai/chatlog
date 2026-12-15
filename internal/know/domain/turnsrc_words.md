# TurnFrom: one turn reader for every hook verdict

## Intent
A hook verdict (a gate at PreToolUse or Stop, a deny note, a stop note's `tool`) judges "the turn": the prompt and the
calls made since the person last asked. Two sources hold it: the transcript (Claude Code's file, written by the harness,
which can lag the hook or be absent: opencode sends no transcript_path) and the session's own hook rows in the store
(written by this hook before the verdict runs). Before this change each reader picked its own source and cut the turn
at the last UserPromptSubmit row; that cut is wrong when a second prompt row lands mid-turn (a queued message), when a
prompt row was never written, and the deny notes and gates had no turn at all without a transcript.

## The one rule
TurnFrom(TurnFromIn) TurnFromOut is pure: one value in, one out.
- The store turn is the session's rows after its last UNBLOCKED Stop row (the Stop row of the running stop is written
  after the verdict, so the last one is the previous turn's end). A Stop row of a stop a hook blocked (Row.Blocked) ends
  no turn: the model goes on in the same turn, so at its next stop the turn still holds the calls and prompts before the
  blocked one. Every prompt row inside is part of the turn. Rows of other events (SessionStart, PreCompact, hook marks)
  are passed over.
- The store turn is usable when the session id is not empty, the rows were read (RowsRead), and the session has at
  least one row (a session the hook never recorded has none: then only the transcript knows it).
- PreferRows (a stop note's tools): the store turn when usable, else the transcript's turn when it has one, else none.
- Otherwise (gates, deny notes): the transcript's turn when it has one (it knows the main thread from a subagent's
  calls; the rows carry no agent), else the store turn when usable, else none.
- Source says which: store, transcript or none; OK = Source is not none. Answer is always the transcript's.
- A store turn's Prompt is the transcript's prompt when the transcript holds a turn (it passes over harness-injected
  entries such as a task notification; a row prompt is the raw text, often a harness frame), else its last prompt row
  ("" when it has none). Prompts are every prompt row, in order. Its Uses are
  the tool rows (PreToolUse, PostToolUse, PostToolUseFailure, PermissionDenied with a tool name), in order: Name = the
  tool, ID = the tool_use_id, Input = the stored input when it is valid JSON, else that text as a JSON string (a cut
  input stays readable and never breaks a reader).
- Note says why the store was not used when the caller may need to log it: an empty session id ("no session id").

## Promise
A caller that gets OK true holds the turn the hook saw: with rows on, a transcript that is missing, empty or behind can
neither hide this turn's call nor lend an older turn's; a queued prompt mid-turn does not cut the turn; a missing prompt
row does not lose it. OK false means nothing could be read, and the caller decides: a stop note with a tool then acts
(ToolsUnknown: a verdict, never a silent pass); a deny or gate passes as before.

## Deferred on purpose
- A turn the person interrupted (Esc) gets no Stop row: its calls stay in the next turn's rows (an extra block, never a
  missed one).
- The tools piece off writes no tool rows: then only the transcript can tell, and a lagging one still lags.
- The rows carry no agent: a store turn counts a subagent's calls too (as the stop note's tools always did).
- A stop whose Stop row was never written (the hook timed out) leaves its calls in the next turn (an extra block, never
  a missed one).
- The pop note's mark (store.TurnInput) stays cut at the prompt row: its mark is written before the turn's first Stop
  row, so a Stop cut would lose it.

## In words, line by line
1. usable := Session != "" and RowsRead and len(Rows) > 0.
2. if PreferRows and usable: return the store turn. if PreferRows and Transcript.OK: return the transcript's.
3. if not PreferRows and Transcript.OK: return the transcript's. if not PreferRows and usable: return the store turn.
4. else return Source none, OK false.
5. Note = "no session id" when Session == "" (whatever the source).
6. store turn: start = index after the last row whose Event is "Stop" and whose Blocked is false (0 when none); for each
   row from start, in order: UserPromptSubmit -> append its Input to Prompts; a tool event with Tool != "" -> append a
   Use; anything else -> skip. Prompt = the transcript's prompt when Transcript.OK, else the last of Prompts.
