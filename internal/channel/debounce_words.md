# Knowledge debounce: words before the code

## Why
A batch writer (a subagent rewriting ~100 global knowledge notes in 4 minutes) made every `chatlog mcp` send one channel
event per key, twice per key on a second pass: ~150 wakes of the main session, ~10% of its context.

## The promise
- The first knowledge piece of a quiet session goes at once, byte for byte as before (Translate's notification).
- Every further knowledge piece within the window that piece opened is held; at the window's end the held pieces go
  as ONE event: `knowledge: N new/changed notes: k1 k2 ... k10 (+M more)`, meta `kind=batch`, `count=N`.
  The heads are left out: the session reads the notes it wants with `kv_read keys [..]`.
- A held batch of exactly one piece goes in the single-piece form (its own notification, the newest one for its key).
- A key counts once per window: a key already sent at the window's opening, or already held, is not counted again;
  a held key written again keeps its first place and takes the newest notification. So a rewrite of the opener's key
  inside its window is not announced again (the session reads the note's newest value when it reads the key).
- Every other event (queue pushes under the channel prefixes, a queue a user named knowledge) is sent at once, as before.
- At Run's normal end (context ended, watcher failed) a held batch is sent, not dropped: the pieces were already read
  from the file past the offset, nothing else would ever send them. A batch its timer is already sending is waited
  for, so nothing is sent after Run returned. A killed process loses what it held (only a normal return flushes).

## Invariants
- At most two knowledge events per window: the opener and the batch; a steady stream is two events per window.
- The batch never comes before its opener: Run is the only one who takes pieces, and it takes the next piece only
  after it sent the opener, so a timer that fires earlier finds nothing held. The 1s minimum window is for the
  debounce's sake, not the order's.
- Send is called from Run and from a window's timer: it must be safe for concurrent use (the real one queues).
- The held state (open, the window's keys, the held pieces, the timer's stop, a generation) is one struct owning its
  unexported mutex; every critical section is a closure run under it with a deferred unlock; no send under the lock:
  the decision is made under the lock, the send after it.
- No time.Now, time.Sleep or time.After in the new logic: time is the Clock port (AfterFunc); the real one is
  time.AfterFunc, the test's fake fires due timers synchronously in Advance.
- A timer that fires after its window was closed (by Stop) does nothing: it carries its window's generation.

## The window knob
- The global note `global/<hooks>channel/knowledge/window` (`<hooks>` the prefix of the `hooks` role, docs/system.md;
  `KnowledgeWindowNote(roles)`), a Go duration (`45s`, `2m`); its first word is read, so the
  note may say why after it. Read through the server like the wake's follow lines: at the start and at each turn until
  the server answers. Until then, and when there is no such note, the default 30s.
- Why a note and not a flag: one write changes it for every session on the host from the next session on, without an
  edit of each session's MCP config; the channel already reads its scope filter from notes the same way.
- A bad value (not a duration, or under the 1s minimum) is the default and one log line (stderr), never a stop: a knob
  the server cannot read must not take the channel or the MCP server down (a bool flag once refused a word and the
  whole MCP server exited). Not
  clamped to 1s: a value that low is a mistake, and the default is the tested behaviour.
- A window changed by the note counts from the next window opened.

## Why 10 keys named
- A key is at most 200 bytes as an attribute, typically 20-50: ten keys keep the line well under ContentMax (1024) and
  readable in one glance; the count says how many there are, `kv_read prefixes` finds the rest.

## Deferred
- No per-kind or per-scope batching: one window per session for all knowledge.
- No project-level override of the window note.
- mcp-go's 100-notification queue limit stays as it was (a batch makes it far less likely to matter).

## The code in plain English
- Shape: the decisions are the pure T in internal/channel/domain (Translate, ParseWindow, WindowNote, Take, Fire, End,
  Batch, Plan, Split: one In and one Out each, table tests). The names below (`parseWindow`, `batch`, `piece`, the
  holder's fields) are now the domain's `ParseWindow`, `Batch`, `Piece`, `State`; the holder in debounce.go keeps the
  lock, the timer and the batch in flight, and translate.go maps roles, knowpush and the store into the domain In.
- channel.go: TranslateOut gets `Knowledge bool`, true only on a knowledge line it sends.
- clock.go: `Clock` with `AfterFunc(d, f) (stop func() bool)`; `RealClock` is time.AfterFunc.
- debounce.go: `parseWindow(note, v)` takes the first word; empty: the default, no warning; a positive Go duration: it; else
  the default and a warning naming the note and the value.
  `holder` has mu, clock, window, open, gen, stop, keys (set of this window's keys), held (pieces in first-seen order).
  `piece(key, n)`: under the lock: closed: open it, gen+1, keys={key}, arm the timer for gen, answer "send now";
  open and key seen: replace a held piece of that key with n, answer "held"; open and key new: add it, answer "held".
  The caller sends n when told "send now".
  `fire(gen)`: under the lock: a gen not current: nothing; else take the held pieces and close. Outside the lock: send
  `batch(held)` when there is one.
  `stopNow()`: under the lock: stop the timer, take the held pieces, close. Outside: Run sends `batch(held)`.
  `batch(held)`: none: nothing; one: that notification; more: the line above, keys in first-seen order, ten named.
- emit.go: RunIn gets Clock (nil: RealClock) and Window (asked like Follows). Run makes the holder after Ready, sends a
  translated knowledge note through `piece`, every other note at once, and on return sends what is held.
- mcpserver/channel.go: with knowledge on, Window reads the global note through the client (no note: empty).
