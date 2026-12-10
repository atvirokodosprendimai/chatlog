# uses: a project reads the notes of the projects it names (words before code)

## Intent
A project declares once, in its own note `uses`, which other projects it reads. Its kv_read, kv_search and hook rag then
also see those projects' notes, read-only, each row marked with its project. Nothing is copied; nothing is written there.

## Invariants
- Only the project's OWN live `uses` row counts (project column = the project's key). `global/uses` is never read for it.
- Not transitive: B uses A, A uses C: B reads A only (A's own `uses` is not followed).
- A uses project's rows are added beside the project's and the global ones; they never win over, hide or replace a row of
  the same key: the reader gets both, told apart by KV.Project. Which row wins between project and global is untouched
  (kvLast's pick, kvScope's NOT EXISTS arm): the uses rows come from their own query (kvLast) or their own OR arm (kvScope).
- project "*", project "global", and a read under `global/` read no uses projects.
- Writes never go to a uses project: kv_write, kv_link and counters are unchanged.

## The reach is asked for, per read (where this differs from the brief, and why)
The brief puts the reach in every KVRead/KVReadFull/kvScope read. Those are also read by code that then WRITES or ACTS:
kvtool.Sweep reads with KVRead and soft-deletes each stale note in `e.Project` (it would delete in A: a write to a uses
project), the hook gates and hook notes (hook/check, hook/on, sit/) would apply A's rules to B's tool calls, wake and
autolink would print and link A's keys as B's. So the store reads uses projects only when the read's context asks:
`store.WithUses(ctx)`. The three normal reads ask: the api handlers of /kv/read (its plain read, every shape) and
/kv/search (both modes; the hook's meaning search goes through it), and the hook rag's word search (ragFind -> KVFind).
Everything else reads exactly as before. The owner's rule (the reach inside the normal reads, kv_read, kv_search, the
hook rag) holds; no separate tool to call.

## PROMISE (what a caller may believe on success)
- `Uses(ctx, UsesIn{Project})` returns the labels (projectLabel: the path under the workspace, else the first alias, else
  the short key; projectpath_words.md) of the projects the project's own live `uses` note names (a name may be such a
  path, `deployments`, `../billing`) and that resolve to a known project other than itself, in the note's order, each
  once; empty when there is no note, the project is "*" or "global", or nothing in it resolves.
- A read with WithUses(ctx) returns every row it returned before, unchanged, plus the selected live (or, with deleted,
  deleted) rows of each uses project, KV.Project = that project's label (projectLabel, as above).
- A read without WithUses(ctx) returns exactly what it returned before.

## DEFERRED on purpose
- A read at a past moment (`at`) uses the uses note as it stands now, not as it stood then.
- Store.Label, used by the rag for both labels, answers the name it was given when the store fails: a failing store
  could then mark the project's own key with @. The rag's searches fail on such a store too.
- No transitive uses, no per-key filter of a uses project's notes (its hook/ and sit/ keys show in a kv_read too: a
  read is harmless; the hook reads that act on them do not ask for uses).
- KVHeads (kvtool similar/dangling) and the walk/rank/sums parts of kv_read do not ask for uses: they act per project.
- The answer's uses list is read once more by the api for the answer (a second read of one note; a write between the two
  could make the line disagree with the rows by that write).

## The note's value, read
- Split on commas and white space; each piece a name. Only the first 20 (usesMax) are read: one read reads at most so
  many projects beside its own; the rest are counted in Unknown ("+N more names not read").
- Resolve each with projectNamed (projectpath_words.md): a path under the project's workspace, or an old name (alias,
  short sha, key) the store knows.
- Skip silently a piece that is the project itself, "*", "global", or a project already named (two spellings of one
  project: the first stays).
- A piece that names no project (a word no project is known by, a path no known root has, an ambiguous short sha, a
  name of two projects) is not read and is SAID: Uses returns it in Unknown, in the note's order. (Resolved at every
  read: a project that appears later is read from then on.) The answer says them (below: "The answer").

## Code in plain English
usesOf(ctx, project) where project is a resolved key:
 1. if project is "*" or "global": return none.
 2. read the last row of key `uses` with project column = project (exactly; '' is never read). None, or the last row is a
    delete: return none.
 3. for each of the first usesMax pieces of the value split by `,` and white space, in order: apply "The note's value,
    read" above; for a kept key compute its label (projectLabel: path, else first alias, else short key). Append (key,
    label); a piece naming no project goes to unknown.
 4. return the list and unknown (with "+N more names not read" when past usesMax).

WithUses(ctx) returns ctx carrying a private marker; usesWanted(ctx) says whether the marker is there.

KVReadFull: after the plain and global reads, if usesWanted(ctx) and the plain selection is not empty and project is
not "*" or "global": for each uses key, kvLast with mode "only this project" (project = ?, no pick); append its rows.
Sorting and compaction as before (by key, then project: rows of different projects never compact).
kvLast gets a parameter `only bool`: when true, the condition is `project = ?` with the uses key; nothing else changes.

kvScope users (kvLatest through KVLatestWith, KVFind): usesScope(ctx, project, prefix, scope, args): when usesWanted(ctx),
project is not "*" or "global" and the prefix is not under global/, and usesOf names at least one key, the scope becomes
`(<scope> OR k.project IN (?, ...))` with the keys appended to its arguments; else unchanged. KVLatestWith resolves the
project and reads uses once for all its batches; KVFind reads uses once and passes them to the same inner read.

## The answer
- api /kv/read: the plain array answer carries the labels in the response header `Chatlog-Uses` (a JSON array) when
  there is at least one and the read named a non-global key, prefix or linked_to; page, walk and sums (JSON objects)
  carry the omitempty field `uses`. /kv/search: the header, when the prefix is not under global/.
- The client reads the header into KVReadUsesOut.Uses / KVSearchUsesOut.Uses (new methods KVReadWithUses,
  KVSearchWithUses; KVRead and KVSearch return their rows as before). An old server sends no header: no line (it read no uses).
- Names of the note that name no project (UsesOut.Unknown, with the "+N more names not read" entry past 20): the header
  `Chatlog-Uses-Unknown` (a JSON array) beside `Chatlog-Uses`, the omitempty field `uses_unknown` of page, walk and
  sums; the client's KVReadUsesOut.Unknown / KVSearchUsesOut.Unknown. Sent only when there is one.
- MCP kv_read (plain) and kv_search: when uses is not empty, the text is `uses: [A, C]` + newline + the JSON as before;
  with unknown names the line goes on ` unknown: [billng]` (`uses: [] unknown: [..]` when none resolved).
- No uses note, or one whose names all resolve: no unknown header, no uses_unknown field, every byte as before.

## Hook rag
ragFind asks KVFind with WithUses(ctx); the meaning search goes through /kv/search, which asks by itself. A found key
whose KV.Project is not "global" and whose Label differs from the project's own Label is said as `key@<label>`
(label = projectLabel: path, else first alias, else short key): one token without spaces as Pick and the rag line need, `@` read as "at project"
as in the alias@<sha> spelling elsewhere. A key of the project or global is said as today.

## Review fixes (part A2)
- Asked per request, not per endpoint: /kv/read and /kv/search read uses only when the request says `uses: true`
  (KVReadRequest.Uses, KVSearchRequest.Uses, omitempty). The MCP kv_read (every shape) and kv_search tools set it;
  KVReadWithUses and KVSearchWithUses send it as the caller set it (never set it themselves; nor do KVRead and KVSearch,
  which call them), so channel.go's wake/
  read and every other client read as before. The rag's meaning search asks through hook.RecallAsksUses(ctx) (set by
  ragFind, read by cmd/chatlog/hooks.go); the prompt's recall does not ask.
- KV.Used (not sent) marks a used project's row. Edges (follow 1) and supersedes marks (follow 2+) are keyed by key name
  in the reader's scope, so they go to the project's own and global rows only; a walk starts from those rows only (no
  duplicate start names).
- A limit goes to the project's own and global notes first; the used projects' fill what is left (KVFind orders own
  first, then bm25; KVSearch keeps own hits up to the limit, then fills with used ones in cosine order). The answer is
  then own first, used after: scores are comparable within each part only.
- The rag's `key@label` is what the rag SAYS, not a key kv_read takes: read it with kv_read project=<label> keys=[key]
  (the api reads a project name through store.ProjectFor, so a path label is that project).
  A key may itself hold `@`, so `x@y` can be a key of the project or key x of project y; the rag line does not tell them
  apart (deferred: no spelling without spaces is free of this).
- The `uses` header and field name the projects the read COVERED (the note's resolved projects), whether or not any of
  their rows matched: "searched in", not "found in". Telling which ones returned rows would need KVReadFull to report
  it (deferred: its signature is shared by many callers).
