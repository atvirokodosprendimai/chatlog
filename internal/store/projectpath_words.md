# A project named by a readable path (words before code, task/tunnel-F)

## Intent
The cross-project names of `uses` (uses.go) and kv_link `o_project` (kvlink.go) take and print a path under the
workspace root (`deployments`, `teisoraos`, `deployments/etar_lt`) instead of a hidden root-commit sha. The old names
(alias, short sha, key) keep working.

## Decisions
- Workspace root: the parent directory of the READING project's root, read from the store's root cache (project_root,
  filled by every hook and CLI call through project.FromCwd). No config knob and no env: every reader of the store (the
  server's api, the hook's rag, the CLI) derives the same workspace with no wiring, and the usual layout
  (~/code/go/teisora/{teisoraos,deployments,chatlog}) needs nothing. A project with several roots (clones, worktrees)
  takes as its root the one whose folder name is its first alias, else the shortest, else the first by name. On a fleet
  host (~/fix/<name> worktrees) the workspace is ~/fix and the paths are the worktree folders (`tunnel-F`): acceptable,
  they are what is on that disk; where a project's root is not in the cache there is no workspace and only the old names
  work (a path is refused, saying so).
- Subfolder storage, no schema change: o_project holds `<key>/<sub>` (the key a whole sha: a key from the root cache is
  always one, and a sha never holds '/'). A stored value splits into key and sub only when the part before its first '/'
  is a whole sha, so every value written before (a key, `path:/x/y`, a literal name) reads as it did.
- Labels: one function names another project for a reader: its root's path relative to the reader's workspace when the
  root is known and inside it, else its first alias, else its short key; `/<sub>` appended when there is one. It prints
  the uses list (header `Chatlog-Uses`, the MCP `uses: [..]` line), the project of uses rows in kv_read/kv_search/the
  rag's word search (KV.Project), Edge.OProject and Reached.Project. The own and global rows keep `label(col)` (short
  key, `global`): a field older clients read. Store.Label (wake's header, the rag's comparison) is unchanged: the rag
  says `key@<KV.Project>` through it, and a path label reads back through it as itself or its project's first alias.

## Invariants
- Resolution never calls store.Projects (a scan of the exchanges); it reads project_root once per call (one row per
  repository root a hook has seen) and the first alias of each root's key in the same statement.
- A path never escapes the workspace: `..` beyond its root resolves to nothing.
- An edge's identity is still (s, p, o, o_project): `deployments` and `deployments/etar_lt` are two edges.

## PROMISE
- kv_link add {o_project: P}: P is `../`-prefixed, holds '/', or is a bare word naming a known root under the
  workspace: it is a PATH. abs = workspace/P (one leading `../` dropped: relative to the reader's root, whose parent is
  the workspace); the longest known root equal to abs or a parent of it gives the key, the rest is the sub. Stored
  `<key>` or `<key>/<sub>`. A path that names no known root is REFUSED, the refusal lists the known paths (the roots
  under the workspace, relative, sorted, at most 20). A bare word that is no known root resolves as before (alias,
  short sha, key) and is checked as before.
- The subject's own project named by a path stores '' (the sub dropped: one edge, one identity, as before).
- kv_read follow 1 prints o_project as the label above (`deployments/etar_lt`); follow 2+ reads the object's head in
  the key's project (the sub is a label only) and prints Reached.Project the same way.
- uses note "deployments, teisoraos": each piece resolves as o_project does (a path, else the old names); a piece
  naming nothing is skipped, as before (a read never fails on the note). Uses labels: `[deployments, teisoraos]`.
- linked_to_project P resolves as o_project and matches the stored value exactly.

## DEFERRED
- Filtering notes by subfolder: the sub is a label carried and printed; the notes read are the whole project's.
- A config knob for the workspace (needs wiring in cmd/chatlog and the hook): add when a layout needs it.
- Refusing an unknown path when the uses note is WRITTEN (today the note's value is free text resolved at read).
- `docs` link objects (a file path in a project, `deployments/etar_lt/README.md`) are not resolved to a project path.

## Code in plain English
projectpath.go:
- ProjectRoot{Root, Key, Alias}; port ProjectRoots{KnownRoots(ctx)}: the Store's reads
  `SELECT root, key, first alias FROM project_root`; a test sets the store's roots to a fake.
- pathsFor(ctx, reader): read the roots; the reader's root = best root of the reader's key (alias name, shortest, by
  name); workspace = its parent, "" when none.
- resolve(name): "" workspace -> not found. Drop one leading `../`; abs = Clean(workspace/name); not inside the
  workspace -> not found. Longest root r with abs == r or abs under r/: key r.Key, sub = the rest. None -> not found.
- isPath(name): starts with `../` or holds '/' and is not `path:`.
- known(): each root under the workspace (not the workspace itself), relative, sorted, unique, the first 20.
- label(key): the best root of key under the workspace, relative; else the first alias; else the short key.
- splitOProject(v) / joinOProject(key, sub).
- resolveName(ctx, paths, name) -> (key, sub, err): isPath: resolve or refuse with known(); bare: resolve as path when
  found, else ResolveProject.
objectProject: the reader is passed; resolveName instead of ResolveProject; a path-found key skips the known check;
key == col -> ''; a sub with a key that is no whole sha -> refuse; store joinOProject.
labelCache: built per read with the reader; of(stored) = label(key) + "/" + sub.
walkEndHeads: the scope of an end is the key part of its project.
uses.go usesOf: each piece through resolveName (refusals skipped as before); label = paths label + sub.
usesCols returns the uses projects (col + label); kvLast rows and kvLatest rows of a uses project take its label.
