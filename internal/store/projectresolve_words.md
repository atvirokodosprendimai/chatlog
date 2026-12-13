# One strict resolver for every project a caller names (words before code)

## Intent
Every project argument (a CLI flag, a request field, an MCP parameter, a link's o_project head) goes through one
function, store.ResolveProject. A path resolves to the project whose repository holds it; a name the store does not
know is refused, never born as a new project. A new project is born only one way: the caller's own default (a new
repository's root-commit key, or an agent's CHATLOG_PROJECT literal), which the door marks on the context (WithOwn).

## PROMISE (what a caller may believe when ResolveProject returns a key and no error)
- "*" and "global" come back as given.
- An alias comes back as its key; a short sha ([526abcd], 526abcd, 526ABCD) as the one whole key it starts.
- A whole root-commit sha and a "path:" key come back as given (lowered when typed in capitals): a new repository's key
  is always accepted.
- A name holding '/' is a path: an absolute path is matched as written (cleaned) against every known repository root,
  the longest root equal to it or holding it; a relative one (app/web, ../lib) under the caller's workspace (the parent
  of its own project's root), or as an old name's head and a subfolder (alias/sub). The key comes back, the subfolder
  dropped.
- Any other name (a word, a hex word, a path no root holds, a "path:" key) comes back as given only when the store has
  seen it as a project key (an alias's key, a note's project, an exchange's key: old literal projects) or when it is the
  caller's own default (compared as typed and lowered). A root that holds a path beats an old literal spelled the same.
- Everything else is refused with ErrUnknownProject (it wraps ErrRefused), naming the aliases the store knows (at most
  20, then "and N more"); an unknown path lists the known paths, all known roots for an absolute one.

## Invariants
- The decision is a pure function of the name and the facts the store read for it; the store reads only what the
  name's form needs (an alias row; the root cache for a path; a prefix scan for a hex word; one EXISTS and the alias
  list for a word).
- A refusal of a short sha that starts several projects stays a plain refusal (not ErrUnknownProject): the name is
  known, it is only too short.
- ResolveProject never recurses past one level: a path's head has no '/'.

## Callers keep their meaning
- FindProject (search): an ErrUnknownProject name gives (the word, [the name], found false), as before: the search reads
  it as part of a path.
- projectNamed: an unknown head is no hit by name (byName false); with no path hit a bare word comes back as
  (word, "", false, nil) for objectProject and uses to refuse or skip in their own words; an absolute name is a path only,
  like ../P.
- Label returns the name on any error; AddAlias refuses an unknown name.

## DEFERRED
- A caller's own default reaching the store: the api, the CLI and the MCP server mark it (WithOwn); until they do, a
  first write under a new literal name is refused.
- (none for an own literal holding '/': it is accepted as own when no root holds the path.)
- Symlinks: a path is compared as written (cleaned), the roots as stored.

## Code in plain English
projectresolve.go:
- classifyProject(name): trim; drop one leading '[' and a trailing ']'; Word = the name lowered when that makes it all
  hex. Form: "" empty; "*" or global scope; a whole sha (Word) or a "path:" prefix key; holding '/' path; 4-64 hex
  (Word) hex; else word.
- decideProject(in): own = Own equals Name or Word. empty -> refused (the old text). scope -> Name. AliasKey set -> it.
  "path:" key neither Known nor own -> ErrUnknownProject; key -> Word. path found -> PathKey. Known -> Word (an old
  literal, also a hex one that starts other shas). hex: one prefix key -> it (a short sha beats an own literal spelled
  the same); several -> refused as before. own -> Own. path: PathErr, else an unknown-path refusal. Else
  ErrUnknownProject naming the aliases.
- listCapped(items): joined by ", ", the first knownPathsMax, then "and N more".
project.go ResolveProject(ctx, name): n = classifyProject; empty or scope -> decide. Read the alias of n.Name; set ->
decide. path: paths = pathsFor(own), projectNamed -> PathKey, PathFound, PathErr. hex: the whole-sha keys that start
with Word. word, hex, path, "path:" key: Known = knownProject(Word); not known and not own: Aliases = AllAliases. decide.
FindProject: ErrUnknownProject -> (Word, [trimmed name], false, nil).
projectpath.go:
- resolve(name): absolute -> abs = Clean(name), every root may hold it; relative -> as before (workspace needed, one
  ../ dropped, inside the workspace, roots inside it). Longest root equal to abs or holding it: key and sub.
- unknown(name): wraps ErrUnknownProject; absolute -> every known root listed; no workspace -> says so; else the known
  paths under the workspace.
- projectNamed: an absolute name is a path only (as ../P); ResolveProject(head) refused with ErrUnknownProject -> head's
  Word, byName false.
