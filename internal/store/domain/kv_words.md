# internal/store/domain, the kv side: intent

What moves: the pure decisions of the kv notes and their links, each as a T `func X(in XIn) XOut` with one In and one Out struct,
exported names prefixed Kv.
- key, value and scope rules (kv.go): key and value shape, global/ scope split, when/expiry parsing, age, the stale mark
- the checks of one write (kv_write.go): the whole plan validation, the if_absent / if_value verdict text, the new-project and shadow warnings
- counters (kv_counter.go): one inc step, the sum of a prefix and of a key, the level cut
- links (kv_link.go): link and object shape, the o_project verdicts, the live-by-label pick, add/delete clash, supersedes loops, the delete decision, predicate rank
- walk (kv_walk.go): the order of a level's links, the far ends of a level, which ends a part returns and walks on, the global/ split of names
- lock (kv_lock.go): the held-children verdict

What stays in internal/store (the shell): every SQL statement, transaction, clock read (`time.Now`), the project/alias resolution,
the *Store methods and the exported types. The shell reads facts, builds the In (translate_kv.go maps store types to domain types),
calls the T, and maps the Out back (a Reason text becomes `refuse("%s", reason)`).

Invariants: the exported API of internal/store does not change (names, signatures, error texts, `errors.Is` chains); no schema change;
the order in which checks run, and so which refusal comes first, is the order of the code before the move. Where a check looped over
a Go map (random order), the T loops in sorted key order: one failing entry gives the same text, several give the first by key.

Promise: the domain imports only the std allowlist and calls no clock; time is an argument. Tests are tables
`[]struct{name; in; want}`, one loop, offline, each test function far under 3 s.
