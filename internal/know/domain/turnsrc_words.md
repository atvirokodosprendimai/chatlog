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
- A TYPED prompt row is a prompt row the person typed: Row.Injected false. The caller marks a row whose text the
  harness put in the person's role (a task notification, a subagent hand-back) by the transcript reader's own rule
  (transcript.Injected), so both sources answer "did the person type this" the same way.
- The store turn wins when it is usable and either PreferRows (a stop note's tools) or it holds a typed prompt row.
  A typed prompt row after the last unblocked Stop row means the hook saw this turn begin: a transcript can then only
  be at this turn or behind it, and one behind still holds the previous turn and its calls (the order check: a recall
  of the previous turn must not let this turn's Edit through). This holds for every verdict kind: stop notes, gates,
  deny notes.
- Otherwise the transcript's turn when it has one (a turn begun by a harness frame alone continues the person's turn
  there), else the store turn when usable, else none.
- Source says which: store, transcript or none; OK = Source is not none. Answer is always the transcript's.
- A store turn's Prompt is the transcript's prompt when the transcript holds a turn and is at this one: the turn has
  no typed prompt row, or TranscriptPromptRow (the transcript's prompt as the hook stores a prompt row: redacted and
  cut by the same field cap) equals the last typed prompt row. Else the last typed prompt row (a transcript behind
  must not lend the previous prompt: a gate's skip and a recall's ask are matched against it). Else "".
  Prompts are every prompt row, in order. Its Uses are
  the tool rows (PreToolUse, PostToolUse, PostToolUseFailure, PermissionDenied with a tool name), in order: Name = the
  tool, ID = the tool_use_id, Input = the stored input when it is valid JSON, else that text as a JSON string (a cut
  input stays readable and never breaks a reader).
- Note says why the store was not used when the caller may need to log it: an empty session id ("no session id").

## Promise
A caller that gets OK true holds the turn the hook saw: with rows on and a typed prompt row of this turn (or PreferRows),
a transcript that is missing, empty or behind can neither hide this turn's call nor lend an older turn's or its prompt;
a queued prompt mid-turn does not cut the turn; a missing prompt row does not lose it (stop notes). A turn with no typed
prompt row (a harness frame alone, a lost prompt row) on a gate or deny note still reads the transcript first (below).
OK false means nothing could be read, and the caller decides: a stop note with a tool then acts (ToolsUnknown: a
verdict, never a silent pass); a deny or gate passes as before.

## Deferred on purpose
- A turn the person interrupted (Esc) gets no Stop row: its calls stay in the next turn's rows (an extra block, never a
  missed one).
- No row source, so a lagging transcript still lags: the tools piece off (no tool rows are written, and none are read),
  or an empty session id (rows are found by session). Then a stop note sees the previous turn (a tracker call of this
  turn can pass unblocked) and a gate or deny note judges the previous turn's calls. What the owner can do: keep the
  tools piece on (the default); a harness that sends no session id has no fix here.
- opencode (no transcript_path) with the tools piece off or no session id: neither source is readable, Source none, a
  gate and a deny note pass. They never deny every call because nothing is readable.
- The rows carry no agent: a store turn counts a subagent's calls too (as the stop note's tools always did); since the
  store turn now wins for gates and deny notes whenever a typed prompt row is there, a subagent's recall counts for the
  main thread's next call, even when the transcript is at this turn and could tell the threads apart. Chosen over
  "transcript's calls when it is at this turn": that path trusts a transcript whose prompt only looks like this turn's (a
  short prompt such as "ok" typed twice) and misses a call the transcript has not written yet. A subagent exists only
  after a main-thread Agent call, which the act gate already weighs (scouts).
- Injected is judged from the stored row's text only (the caller's transcript.Injected on Input): the row has no
  origin, so a harness message marked only by a non-human origin (a cross-session message in plain text) counts as
  typed, and a frame longer than the field cap, cut before its closing tag, may no longer read as one. Then the frame's
  text is the turn's Prompt (a gate's skip and a recall's ask see it) and the rows win as for a typed prompt.
- Cost: a gate or deny note that needs the turn now reads up to 2000 of the session's rows on every such call (the stop
  note's tools already did) and runs Injected on each prompt row among them; not measured yet.
- A turn begun only by a harness frame (no typed prompt row) reads the transcript first: a lagging one lags there.
- A prompt whose stored row differs from the transcript's text (a whitespace or reminder difference) is taken as
  "transcript not at this turn": Prompt is then the stored row, redacted and cut at the field cap.
- A stop whose Stop row was never written (the hook timed out) leaves its calls in the next turn (an extra block, never
  a missed one).
- The pop note's mark (store.TurnInput) stays cut at the prompt row: its mark is written before the turn's first Stop
  row, so a Stop cut would lose it.

## In words, line by line
1. usable := Session != "" and RowsRead and len(Rows) > 0. st := the store turn of Rows (6); typed := st holds a row
   with Event UserPromptSubmit and Injected false.
2. if usable and (PreferRows or typed): return st.
3. if Transcript.OK: return the transcript's turn.
4. if usable: return st. else return Source none, OK false.
5. Note = "no session id" when Session == "" (whatever the source). Answer = Transcript.Answer always.
6. store turn: start = index after the last row whose Event is "Stop" and whose Blocked is false (0 when none); for each
   row from start, in order: UserPromptSubmit -> append its Input to Prompts, and when Injected is false remember it as
   the last typed prompt; a tool event with Tool != "" -> append a Use; anything else -> skip.
   Prompt: if Transcript.OK and (no typed prompt or TranscriptPromptRow == the last typed prompt): the transcript's
   prompt; else if a typed prompt: the last typed prompt; else the last of Prompts ("" when none).
