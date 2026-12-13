# chatlog call and kv dump: every MCP tool from a shell, and notes that replay

Up: index.md

## What it is
- `chatlog call [TOOL]` is the general CLI face of every MCP tool. It runs the MCP server's own tool table
  (`mcpserver.Tools` = `newServer(...).ListTools()`), so a tool added to the server has its CLI face with no CLI code and
  no second copy of any handler or argument decode.
- stdin is NDJSON, one line per call. With TOOL, a line is that tool's MCP arguments object. Without TOOL, a line is
  `{"tool": "NAME", "args": {...}}`. Lines run strictly one after another, so a kv_link after a kv_write sees the note.
- stdout is one JSON line per input line: a JSON answer compacted, a text answer `{"text": "..."}` (kv_read and
  kv_search prepend a `uses:` line when they also read used projects), an error `{"error": "..."}`. A bad line never
  stops the next. The exit is 1 when any line failed, with `chatlog call: N of M lines failed` on stderr.
- `chatlog call --list` prints `name<TAB>description` per tool, from the same table.
- `chatlog kv dump [--prefix P]... [--project X]` reads the notes (kv_read, full and follow 1) and prints, through the
  pure `mcpserver.DumpLines`, one kv_write line per note (head, body, expiry) and then one kv_link line per note with
  out-edges. `chatlog kv dump --prefix x/ | chatlog call` replays x/ into the store the second command talks to.
- A global note dumps as key `global/<key>`, project `global`. A project note dumps under the project's whole key (not
  the `[short sha]` label kv_read prints), so a replay names the same project.

## How it was proven (2026-12-13, host-1)
- Unit, offline: `TestCall` (fake handler table), `TestEveryToolHasCallFace` (every tool tools/list names answers call;
  a mutant that removed kv_write from the table turned it red), `TestDumpLines`, `TestDumpRoundTrip` (decodes every line
  with kv_write's and kv_link's own decode; a mutant that dropped bodies turned it red).
- e2e, two scratch servers (`--source` an empty dir, `--idle 0`): made-up notes with a body, an expiry and two edges
  written through `call`, dumped, replayed into the second store and dumped again: the two dumps were equal. The same
  for a global note with an edge. A 17 MB line answered its own error and the next line was written.

## Known limits (DEFERRED)
- A dump of a note whose expiry has passed fails that note's replay line: the store refuses a past expiry.
- A project note replayed into a store that never saw the project lands under its whole key when that key is a root-commit
  sha; a `path:` key or an old literal name the new store does not know is refused (an unknown project is never made).
- A prefix dump carries the out-edges of the dumped notes only: an edge into the prefix from a note outside it is not
  dumped, and an edge out of it replays even when its object is not in the new store.
- `call` builds the table the way `chatlog mcp` does, which asks the server for the project of the directory (up to 2 s
  when nothing answers), `--list` too.
- `call` does not start a server (as `chatlog search` does not): with none on the socket each line answers the socket
  error and the exit is 1; `chatlog mcp` is the face that autostarts.
- A dump is not a snapshot: notes and edges are two reads, so a write between them can show. A replay writes every
  value as it was dumped, over a newer one, and adds history rows; run it twice and the store holds the same values.
- An older server ignores `full` and `follow`: bodies (refused at dump when has_body is sent) or edges can be missing.
  Restart the server with the same binary first.
- The store files out-edges by key name, so a key that is both a project and a global note gets both sets of edges on
  each row; an edge's `o_project` is the label the reader saw (it can be a path), read again from the replay's cwd.
- A line longer than 64 MiB (`mcpserver.CallLineMax`) answers its own error without being held; the store refuses far
  smaller requests itself.
- No chat dump (`chatlog export` dumps exchanges); no per-tool flags (args are JSON only). The older faces (`search`,
  `status`, `kv link`, `q`) stay as they are.
