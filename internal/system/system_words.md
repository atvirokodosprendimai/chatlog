# internal/system in words

Up: ../../docs/system.md

Intent: the one place chatlog asks which prefix, list, word or text plays a role. Invariants: every role resolves (note,
else default); no two single-prefix roles resolve to one prefix; Resolve and Fill are pure.

## Resolve(notes)

1. Index the notes by key.
2. For each role of the table, in table order: start from its default, source "default". If a note `system/<role>`
   exists and Check accepts its value for the role's kind, take it, source "note"; else keep the default, source
   "default (invalid note: <why>)", and add a warning.
3. unshare: walk the table again; for each role of kind prefix whose value is not "-": if no earlier role holds that
   prefix, it holds it now. Else its value becomes its default; when that default is held too, equals the taken prefix,
   or is "-" on a role that is not optional, its value becomes "-". A warning names both roles; a role that falls back
   to a free default holds it.
4. A note under `system/` that is neither under `system/text/` nor a role of the table is a warning.
5. texts: each note whose key is `system/text/<name>` with no further `/` gives the text `<name>`: its body when not
   empty, else its value. A key with one more segment is not a text.

## Check(role, value)

- Empty: refused. "-": accepted when the role is optional or its kind is a list or a pattern, else refused.
- prefix: ends in "/", does not start with "/", holds no "//" and no space, is not under `system/`.
- prefixes: each space-split field is a prefix as above.
- word: no space, tab or newline. words: any.
- duration: a Go duration or a whole number of days `Nd`; over zero.
- pattern: compiles as a Go regular expression.

## Fill(text, vars)

Walk the text byte by byte. `{{` writes `{`, `}}` writes `}`. A `{` that starts `{name}` or `{name:source}` (name: a
letter or `_`, then letters, digits or `_`; no `{` before the closing `}`) is a var: its value from vars is written, or,
when vars has no such name, the var as written, and the name goes to Unknown (once, sorted). Any other byte is written
as it is. One pass: a written value is never read again.

## PROMISE / DEFERRED

PROMISE: a role always has a value of its kind; Fill never fills a var the caller did not give. DEFERRED: per-project
roles; checking a value on write (a bad value reads the default and warns); checking a text's vars against the table.
