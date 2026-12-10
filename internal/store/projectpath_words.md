# A project named by a readable path (words before code, task/tunnel-F)

## Intent
The cross-project names of `uses` (uses.go) and kv_link `o_project` (kvlink.go) take and print a path under the
workspace root (`deployments`, `billing`, `deployments/etar_lt`) instead of a hidden root-commit sha. The old names
(alias, short sha, key) keep working.

## Decisions
- Workspace root: the parent directory of the READING project's root. That root is the one the request came from when
  it says (store.WithRoot: the api sets it from the request's cwd, which the MCP server now sends) and the root cache
  maps it to the reading project; else the root cache's best root of the reading project (the folder named as its first
  alias, else the shortest path, else the first by name). No config knob and no env: the usual layout
  (~/code/{billing,deployments,chatlog}) needs nothing. On a fleet host (~/fix/<name> worktrees) the workspace is ~/fix
  and the paths are the worktree folders (`tunnel-F`): acceptable, they are what is on that disk. Where a project's root
  is not in the cache there is no workspace and only the old names work (a path is refused, saying so).
- The root cache (project_root) is filled by every entry point that names its project from a cwd: the hook and the CLI
  (project.Resolve with the store as cache), the ingest of transcripts, and now the api for every request that carries a
  cwd, even when it also names its project: the MCP server sends its root as cwd on kv_read, kv_search, kv_write and
  kv_link, so a project is known by path once its MCP server has been used once. The api records it through its
  resolver port (ServeIn.FromCwd, project.FromCwd by default; a test passes a fake). The cache is never pruned: a root
  that moved stays; the request's own root outranks it.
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
- kv_link add {o_project: P}. P with a leading `../` is a PATH only: abs = workspace/P without the `../` (relative to
  the reader's root, whose parent is the workspace); the longest known root inside the workspace equal to abs or a parent
  of it gives the key, the rest is the sub. Any other P is tried both ways: as a path (above) and as an old name, whose
  head (the part before the first '/') is an alias, a short sha or a key the store knows, the rest the sub. One hit
  wins; two hits on one project agree; two hits on two projects are REFUSED, naming both (say `../P` for the folder, the
  sha for the other). No hit: a P with '/' is REFUSED, listing the known paths (the roots inside the workspace, relative,
  sorted, at most 20); a bare word resolves as before (ResolveProject) and is checked as before. Stored `<key>` or
  `<key>/<sub>`.
- A DELETE is never refused by its name: a name that resolves to nothing (or to two projects) is stored as written, so
  a delete of a link whose project is gone does not fail; `<sha>/<sub>` always names a stored value exactly.
- The subject's own project named by a path stores '' (the sub dropped: one edge, one identity, as before).
- kv_read follow 1 prints o_project as the label above (`deployments/etar_lt`); follow 2+ reads the object's head in
  the key's project (the sub is a label only) and prints Reached.Project the same way.
- uses note "deployments, billing": each piece resolves as o_project does (a path, else the old names); a piece
  naming nothing is skipped, as before (a read never fails on the note). Uses labels: `[deployments, billing]`.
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
- pathsFor(ctx, reader): read the roots; the reader's root = the ctx's root (WithRoot) when a cached root of the
  reader's key equals it, else the best root of the reader's key (alias name, shortest, by name); workspace = its
  parent, "" when none.
- resolve(name): "" workspace -> not found. Drop one leading `../`; abs = Clean(workspace/name); not inside the
  workspace -> not found. Longest root r inside the workspace with abs == r or abs under r/: key r.Key, sub = the rest.
- known(): each root under the workspace (not the workspace itself), relative, sorted, unique, the first 20.
- projectLabel(key): the best root of key under the workspace, relative; else the first alias; else the short key.
- splitOProject(v) / joinOProject(key, sub).
- projectNamed(ctx, paths, name) -> (key, sub, found, err): `*`/global as they are; `../P`: resolve or refuse (unknown:
  the known paths, or no workspace); else byPath = resolve(name), byName = ResolveProject(head before '/') is a known
  project (knownProject), sub = the rest; both on two keys: refuse naming both and `../name`; one: it, found; none:
  with '/' refuse as unknown, bare: ResolveProject's word, found false.
objectProject(labels, col, o, oproject, known, lenient): the root cache from labels (once per call); a refused name
with lenient (a delete) -> the name as written; key == col -> ''; a sub with a key that is no whole sha -> refuse; known
and not found -> refuse naming `chatlog project ls` and the known paths; store joinOProject.
labelCache: built per call with the reader; projectPaths read once; of(stored) = label(key) + "/" + sub.
walkEndHeads: the scope of an end is the key part of its project.
uses.go usesOf: each piece through projectNamed (refusals and not found skipped; a key seen keeps its first spelling).
usesCols returns the uses projects (col + label); kvLast rows and kvLatest rows of a uses project take its label.
api requestProject(ctx, fromCwd, st, name, cwd): with a cwd, id = fromCwd(cwd, st) (records the root), ctx =
WithRoot(id.Root); the project is the name when given, else id.Key; no cwd: the name, else global.
mcpserver: kv_read, kv_search, kv_write, kv_link send Cwd = here.Root ("" under CHATLOG_PROJECT: nothing sent).

## Round 2 (review of F)
- The sub is not checked: no file system port reaches the project's folder from the store (the server may not even run
  on the host of that folder). A typo in the sub is stored and printed as written; delete it by the same words.
- An absolute path (`/home/x/deployments`) is joined under the workspace like any other and so names nothing there:
  refused. Symlinks are not resolved: the roots are stored resolved (project.FromCwd), a path is compared as written.
- `deployments, deployments/etar_lt` in one uses note keeps the first (one project is read once; its label is the
  first spelling).
- kv_link reads the root cache once per call (the labelCache holds it), not once per link.
- The hook's rag reads with no request root: its workspace is the cache's best root of the project (it records its
  root at every call, so it is there).
