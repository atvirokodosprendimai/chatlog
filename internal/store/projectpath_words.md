# A project named by a readable path (words before code)

## Intent
The cross-project names of `uses` (uses.go) and kv_link `o_project` (kvlink.go) take and print a path under the
workspace root (`svc`, `lib`, `svc/sub`) instead of a hidden root-commit sha. The old names
(alias, short sha, key) keep working.

## Decisions
- Workspace root: the parent directory of the READING project's root. That root is the one the request came from when
  it says (store.WithRoot: the api sets it from the request's cwd, which the MCP server now sends) and the root cache
  maps it to the reading project; else the root cache's best root of the reading project (the folder named as its first
  alias, else the shortest path, else the first by name). No config knob and no env: the usual layout
  (~/code/{lib,svc,chatlog}) needs nothing. Where projects are worktrees of one folder (~/work/<name>) the workspace is ~/work
  and the paths are the worktree folders (`task-x`): acceptable, they are what is on that disk. Where a project's root
  is not in the cache there is no workspace and only the old names work (a path is refused, saying so).
- The root cache (project_root) is filled by every entry point that names its project from a cwd: the hook and the CLI
  (project.Resolve with the store as cache), the ingest of transcripts, and the api for a request that carries a cwd
  (the MCP server sends its root as cwd on kv_read, kv_search, kv_write and kv_link). The api records a cwd's root only
  when the cwd's project is the project the request names (compared by ResolveProject, an old name) or the request names
  none: a caller in one folder naming another project never writes that folder into the cache. It names the cwd's
  project through its resolver port (ServeIn.FromCwd, project.FromCwd by default; a test passes a fake) with the cache
  for reading only, and records the root itself (repositories only: a whole-sha key). A failed write of the cache is
  logged (PutRootKey; putRootKey returns it). The cache is never pruned: a root that moved stays; the request's own root
  outranks it.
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
- Resolution never calls store.Projects (a scan of the exchanges); it reads project_root (one row per repository root
  a hook has seen, with the first alias of each root's key in the same statement) once per request marked with
  WithRoot (the api marks every kv request), else once per store call (one kv_link: once for all its links).
- A path never escapes the workspace: `..` beyond its root resolves to nothing.
- An edge's identity is still (s, p, o, o_project): `svc` and `svc/sub` are two edges.

## PROMISE
- o_project is at most 256 bytes (OProjectMax) and holds no control character: else REFUSED, before any resolution.
- kv_link add {o_project: P}. P with a leading `../` is a PATH only: abs = workspace/P without the `../` (relative to
  the reader's root, whose parent is the workspace); the longest known root inside the workspace equal to abs or a parent
  of it gives the key, the rest is the sub. Any other P is tried both ways: as a path (above) and as an old name, whose
  head (the part before the first '/') is an alias, a short sha or a key the store knows, the rest the sub. One hit
  wins; two hits on one project agree; two hits on two projects are REFUSED, naming both (say `../P` for the folder, the
  sha for the other); a head that is an ambiguous short sha is no hit when the path hits (else refused as before). No
  hit: a P with '/' is REFUSED, listing the known paths (the roots inside the workspace, relative, sorted, at most 20); a
  bare word no project has comes back as typed, found false, and is checked as before. An absolute P is a PATH only,
  matched against every known root (projectresolve_words.md). Stored `<key>` or `<key>/<sub>`.
- A DELETE finds the live edge. A name that resolves to a known project deletes that project's edge, as an add would
  store it. A name that names no project now (refused, or a word no project is known by: an alias removed since, a root
  gone from the cache) is matched against the subject's live (s, p, o) edges in its scope: the one whose o_project reads
  as that name (its label now, or the stored value itself, so `<sha>/<sub>` always names it) is deleted. None or several
  of the live ones read so: REFUSED, naming the live ones' labels. No live edge of (s, p, o) names a project: the name
  is stored as written (its tombstone cancels nothing, as a delete of a link that is not there always did).
- The subject's own project named by a path stores '' (the sub dropped: one edge, one identity, as before).
- kv_read follow 1 prints o_project as the label above (`svc/sub`); follow 2+ reads the object's head in
  the key's project (the sub is a label only) and prints Reached.Project the same way.
- uses note "svc, lib": each piece resolves as o_project does; a piece naming no project is not read and
  is said (UsesOut.Unknown); only the first 20 names are read (uses_words.md). Uses labels: `[svc, lib]`.
- linked_to_project P resolves as o_project and matches the stored value exactly; a name that resolves to nothing is
  refused.
- A request's project name (api requestProject) is read by store.ProjectFor as its cwd's project reads it: a known path
  or old name gives its key (the sub dropped: a request reads a whole project), so `kv_read project=lib` reads the
  project whose folder is lib; any other name, or one projectNamed refuses, goes on as given (ResolveProject: "*",
  global, the caller's own project, its refusal of an unknown name or an ambiguous short sha).

## DEFERRED
- Filtering notes by subfolder: the sub is a label carried and printed; the notes read are the whole project's.
- A config knob for the workspace (needs wiring in cmd/chatlog and the hook): add when a layout needs it.
- Refusing an unknown path when the uses note is WRITTEN (today the note's value is free text resolved at read).
- `docs` link objects (a file path in a project, `svc/sub/README.md`) are not resolved to a project path.

## Code in plain English
projectpath.go:
- ProjectRoot{Root, Key, Alias}; port ProjectRoots{KnownRoots(ctx)}: the Store's reads
  `SELECT root, key, first alias FROM project_root`; a test sets the store's roots to a fake.
- pathsFor(ctx, reader): read the roots; the reader's root = the ctx's root (WithRoot) when a cached root of the
  reader's key equals it, else the best root of the reader's key (alias name, shortest, by name); workspace = its
  parent, "" when none.
- resolve(name): absolute -> abs = Clean(name), any known root may hold it. Relative: "" workspace -> not found; drop
  one leading `../`; abs = Clean(workspace/name); not inside the workspace -> not found; only roots inside the
  workspace. Longest root r with abs == r or abs under r/: key r.Key, sub = the rest.
- known(): each root under the workspace (not the workspace itself), relative, sorted, unique, the first 20.
- projectLabel(key): the best root of key under the workspace, relative; else the first alias; else the short key.
- splitOProject(v) / joinOProject(key, sub).
- projectNamed(ctx, paths, name) -> (key, sub, found, err): `*`/global as they are; `../P` or an absolute path: resolve
  or refuse (unknown: every root for an absolute path, the known paths, or no workspace); else byPath = resolve(name);
  ResolveProject(head before '/'): a refusal with byPath -> the path; an unknown head -> no hit by name; byName = that
  key is a known project (knownProject), sub = the rest; both on two keys: refuse naming both and `../name`; one: it,
  found; none: with '/' refuse as unknown, bare: the word as typed, found false.
- WithRoot(ctx, root) puts one request's state in ctx: its root, and the roots read at the first knownRoots (then kept).
- ProjectFor(Reader, Name): pathsFor(Reader), projectNamed; found -> key; refused or not found -> Name as given.
objectProject(labels, col, l Link, known, lenient): caps (OProjectMax, control characters); the root cache from labels
(once per call); with lenient, a refused or not found name -> liveByLabel; key == col -> ''; a sub with a key that is
no whole sha -> refuse; known and not found -> refuse naming `chatlog project ls` and the known paths; store
joinOProject.
liveByLabel(labels, col, l): read the (s, p, o) rows of col with o_project; the last row per o_project says live; one
live one whose label (or value) is the name -> it; no live one -> the name as written; else refuse naming the labels.
labelCache: built per call with the reader; projectPaths read once; of(stored) = label(key) + "/" + sub.
walkEndHeads: the scope of an end is the key part of its project.
uses.go usesOf -> (projects, unknown): the first usesMax names through projectNamed (the project itself, *, global, a
key seen: skipped; refused or not found: unknown); "+N more names not read" when past usesMax.
usesCols returns the uses projects (col + label); kvLast rows and kvLatest rows of a uses project take its label.
api requestProject(ctx, fromCwd, st, name, cwd): no cwd: WithRoot(""), the name through ProjectFor (reader ""), else
global. With a cwd: id = fromCwd(cwd, read-only cache); own = no name, or ResolveProject(name) == id.Key; own and a
whole-sha key: PutRootKey(id.Root, id.Key); ctx = WithRoot(own ? id.Root : ""); the project: id.Key with no name, else
ProjectFor(reader id.Key, name).
mcpserver: kv_read, kv_search, kv_write, kv_link send Cwd = here.Root ("" under CHATLOG_PROJECT: nothing sent).

## Limits said plainly
- The sub is not checked: no file system port reaches the project's folder from the store (the server may not even run
  on the host of that folder). A typo in the sub is stored and printed as written; delete it by the same words.
- An absolute path (`/abs/path/svc`) is matched as written (cleaned) against every known root, inside the workspace or
  not. Symlinks are not resolved: the roots are stored resolved (project.FromCwd), a path is compared as written.
- `svc, svc/sub` in one uses note keeps the first (one project is read once; its label is the
  first spelling).
- The hook's rag reads with no request root: its workspace is the cache's best root of the project (it records its
  root at every call, so it is there). It says a used row's key as `key@<KV.Project>` through Store.Label: a path label
  reads back as itself, except a folder named as another project's alias, which reads as that project's first alias.
- A request that names a project and comes from another project's folder reads paths from the named project's best
  root, not from its cwd (that root is not the reader's).
