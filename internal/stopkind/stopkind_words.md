# stopkind: the kinds of an answer's blocks, judged at stop (words before code)

Up: docs/hooks.md, "kind (action), mode log|block"

## Intent

A session writes each block of a turn's last answer under a kind: `problem: <key> ...`, `solution: <key> ...` or
`neutral: ...`. The kinds are the session's; this package only reads them. At Stop, a hook note with `action = kind`
judges the answer: a block with no kind, a problem whose key was never looked at, a solution with no link and no proof
each make a finding; a problem whose key already has solutions in memory makes a finding that carries the top
MaxSolutions of them, so the next answer is written with them. The hook blocks the stop once (mode block) or only
records the verdict (mode log).

## The pipe

    Stop event -> [shell: answer, the turn's calls (kv_read, kv_write, kv_link inputs), the solutions of each
    problem key (store edges solved_by/fixed_by both ways + the solution notes' heads, times, link counts)]
    -> Judge(In) -> Out{Block, Reason, Count} -> [hookon Act: kind row | kind-miss row | block reason]

Judge is pure: no clock, store, file or process; the shell reads, Judge decides.

## Split (the blocks of an answer)

- Lines are split on "\n". A fence line is a line whose trimmed text starts with three backticks and holds no other
  three backticks after them (a line that opens and closes a fence, such as ```x```, is a plain line). A line between two
  fence lines that pair up is never a kind line. A fence line with no closing fence line after it opens nothing: it and
  the lines after it are read as plain lines (an answer cut mid-fence cannot hide a later block).
- A kind line is a line whose text, after trimming spaces, cutting one leading list or quote mark (`- `, `* `, `+ `,
  `> `, a number with `.` or `)` and a space such as `1. `, or a heading `#` to `######` and a space), and the markdown
  bold marks `**` around the word, starts with `problem:`, `solution:` or `neutral:` (case-insensitive). Forms taken:
  `problem: k`, `- problem: k`, `> problem: k`, `1. problem: k`, `## problem: k`, `**problem:** k`, `**problem**: k`.
- Each kind line starts a new block; the block holds its lines up to the next kind line (a paragraph, a list or a table
  after a kind line belongs to that block: a block is a kind line and what follows it, not one paragraph).
- The lines before the first kind line are the lead. A lead whose every non-blank line starts (trimmed, lowercased) with
  one of Lead (nil: DefaultLead `attention:`, `neglected:`, `sit/`; an empty prefix in Lead is skipped, never a match
  for every line; an empty non-nil Lead allows nothing) is no block. Any other non-blank lead is block 1 with Kind "".
- Key: for problem and solution, the first word after the kind's colon, with backticks, `*`, quotes (`"`, `'`) and
  brackets (`(`, `[`, `{`) cut from its front and those plus `)`, `]`, `}`, `.`, `,`, `;`, `:` cut from its end; a word
  with no `/` then is no key (Key ""); else Key = Norm(word). Neutral has no key.
- N is the block's place, from 1, counting the lead block when there is one.
- An answer that is empty or only spaces has no blocks.

## Norm (one key, one spelling)

`global/` cut from the front, `@<label>` cut from the end (the last `@` after the last `/`). `known/x`, `global/known/x`
and `known/x@proj` are one key.

## Evidence (a proof in text)

True when the text holds any of: a hex word of 7 to 40 characters, any case, with at least one digit and one letter a-f
(a sha); `rc=N` or `rc N`; `exit N` or `exit code N`; a count: `N/M` or `N` followed by one of the words `passed`,
`failed`, `ok`, `green`, `red`, `tests`, `rows`, `cases`, `killed` (a bare `N/M` such as `24/7`, `1/2` or `12/15` is no
proof); `run N` or `run #N`; `#N` (a PR or an issue). Dashed dates (`2026-12-15`, `12-15`) are none of these. For a
solution block, Evidence reads the block text with the kind word and the key cut from its first line (a key that looks
like a sha is not its own proof).

## Rank (the solutions of one problem)

Proven first (Evidence of the solution's head). Among proven: newest first (Time, unix seconds, larger first). Then
more links first (Links). Then newer first. Then by Key ascending. Rank returns a sorted copy; the input is unchanged.

## Judge (the findings, in block order)

For each block:
- Kind "": `block N: no kind (problem:, solution: or neutral:)`.
- neutral: nothing.
- problem, Key "": `block N problem: no key`.
- problem with solutions (len(Solutions[Key]) > 0): `block N problem: K has known solutions, answer with them:` and one
  line per ranked solution, at most MaxSolutions: `  - <key>: <head's first line, cut to SolHead bytes>` (`  - <key>`
  when the head is empty). No call is asked of such a problem.
- problem with none: some call of the turn has Norm(K) in Read or Wrote, else `block N problem: K was neither kv_read
  nor kv_written in this turn`.
- solution, Key "": `block N solution: no key`.
- solution: a link of the turn whose relation is solved_by (P `solved_by` or `fixed_by`) FROM the problem: Norm(S) is K
  (the solution block names the problem it solves; a link that only has K as its object does not count), else
  `block N solution: no kv_link solved_by from K in this turn`; and Evidence(the block text without its kind and key),
  else `block N solution: no proven_by (a sha, rc=, exit, a count with its word, run or #N) in the block`.

Out: Count = the number of findings (a solutions finding with its lines is one); Block = Count > 0; Reason = "answer
blocks: " + the findings joined by "\n" when Count > 0, else "" (a pass says nothing). The same key in two blocks is
judged in each (two findings). In.Calls and In.Solutions may be nil. In.Solutions is looked up by Norm(key): Judge
reads a map keyed `global/known/x` or `known/x@p` as `known/x` (lists of one normalised key are joined).

## PROMISE

Given the same In, Judge returns the same Out (no state, no clock). Judge passes (Count 0) only when every block has a
kind, every problem key without known solutions was read or written in the turn, no problem key has known solutions
(those are always a finding: the reason carries them so the next answer uses them; the hook shows them once, as the
stop after a block passes), and every solution was linked from its problem and proven in its block.

## DEFERRED, on purpose

A kv call made through the chatlog CLI in Bash is not read as a call (only the MCP tools are); a key named inside a
prefix read (kv_read prefixes) does not count as read; which turn reader feeds Calls is the shell's (the transcript's
turn today); a key with `@label` (a used project's note) is compared without its label, as calls carry no project, and
the shell reads its solutions in the hook's own project scope (global notes are found there, a used project's are not).
