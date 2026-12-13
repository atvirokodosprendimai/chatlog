# A hook forwarded to the server (`chatlog hook` over the socket)

## Intent
`chatlog hook EVENT` opened the store in its own data dir and did every read and write there; only the notes' search by
meaning went over the socket. When the socket leads to a server on another machine (a forwarded socket), the hook filled
an empty local database and read none of the server's hook notes, gates, situations, rules or counters: a failure there
was never counted, never recalled, never owed a solution. Now the hook sends the whole event to the server it can reach,
and the server runs the same handler (hook.RunAnswer) on its own store. The first-use help it plans is run back on the
client's host (internal/helprun), with the client's PATH and HOME.

## Invariants
1. One handler. The server's POST /hook and the local path both run hook.RunAnswer with a hook.Deps made by hookDeps
   (cmd/chatlog/hookdeps.go); nothing of the hook's logic exists twice. Both client paths print through one step
   (clientHelp, cmd/chatlog/hookhelp.go).
2. Never block the session. No socket, a socket nobody listens on, a server without /hook (404), a server that refused
   the request before any hook ran (400), or a connection closed before any answer: the event is handled on the local
   store, exactly as before. Every path exits 0.
3. One event, one handling. Once the server has the request (an answer came, a 500, or the bound ran out after it was
   sent), the local store is not written: a slow server costs that event's context, never a second record of it. One
   exception, chosen: a connection closed before any answer is read as "no server" even when the request was written,
   since that is how a forwarded socket answers when the far machine is off; a server that dies between its commit
   and its answer then records the event twice. The project decides it: nothing may be lost (a rare double is the
   lesser harm).
4. The project is named where the cwd exists: on the client. It resolves the event's cwd (project.Resolve: the
   override CHATLOG_PROJECT, else the repository's root commit, else "path:<root>"), asks the server for the key its
   root cache holds for that root (api.Client.ProjectOf, bounded on its own before the budget; no answer keeps the
   client's key) and sends the key; a worktree of a repository on another machine is then the same project as the checkout the server knows.
5. The answer is {out, first_runs}. The client runs first_runs, the first-use help the server planned, on its own host
   with its own PATH and HOME (internal/helprun) and adds their text to out; the server never starts a program. No
   first_runs: out is printed byte for byte. An older client ignores the field (no help shown, the call goes on); an
   older server sends none (its out already holds the help it ran itself).

## Promise
When `chatlog hook EVENT` returns after a server answered, the event was recorded, counted and judged by the server's
store and notes, and stdout holds what that handler answered. When no server answered, the local store did all of it.

## Deferred (on purpose)
- A transcript path is read on the server only when it is a regular file under the server's own sources (--source,
  ingest.Covers, the pattern list Files walks): a remote machine's transcript is not ingested by its hooks, and no
  caller on the socket can make the server read another file (a security review found that before, any path,
  /dev/zero, grew the server to 8 GB). Remote transcripts are another task.
- No cache of a repository's root commit on the client: measured at most 0.07 s per call on 22 repositories; it
  runs before the hook's budget starts, so git's own bound never spends the forward's.
- No authentication beyond the socket's own file permissions, as for every other endpoint; no cap on concurrent
  /hook requests (the socket's owner is trusted, as for /kv/write).
- The server's config.json (hooks.off, sizes) governs a forwarded event, read at server start; a forwarded event keeps
  a server started by `chatlog mcp` from idling out while sessions run. The one exception: the first-use help text the
  client adds is cut to the CLIENT's hooks field cap (it runs and says it there).
- A PreToolUse forwarded and its PostToolUse handled locally (the server went away between them) leave a half row in
  each store.

## The code in words
Client (cmd/chatlog/hooks.go, hook command):
1. Read stdin whole, at most 64 MiB (as hook.Run reads it); a read error is logged.
2. Only a JSON object is forwarded. Decode only its cwd; resolve the project of that cwd on this host (project.Resolve
   with no store cache), before the hook's budget starts.
3. Ask the socket: POST /hook {event, input, project, know_hook, entrypoint} within the hook's bound (3 s).
4. An answer with status 200: run its first_runs here (helprun.Step with this host's PATH and HOME, the event's cwd,
   one deadline helprun.Budget detached from the spent forward; then helprun.Merge into Out, a merge error logged and
   Out printed as it came), print, exit 0. Local store never opened.
5. No server (dial failed, 404, 400, or the connection closed before any answer, the ctx still live): open the local
   store and run hook.RunAnswer on the bytes read in 1, then the same client step as in 4, and print.
6. Any other failure (the bound passed after sending, a 500): log it to hooks.log, print nothing, exit 0.
Server (POST /hook in internal/api, wired in cmd/chatlog/main.go serveHook):
1. No Hook function given to Serve: 404 before the body is read (the client falls back).
2. Read the body, at most hookMax; refuse unknown fields, and an input that is absent, null or not an object (400).
3. Blank each transcript path of the input that ingest.Covers refuses (logged); the input is passed untouched when
   none is.
4. Run hook.RunAnswer(event, input) with hookDeps{the server's store, data dir and config; Recall = the same search
   /kv/search runs; Project, KnowHook, Entrypoint from the request}, under its own bound (2/3 of the client's,
   detached from the client's ctx, so a client that gives up never cuts an event half done); its error goes to the
   server's hooks.log, never to the client.
5. Answer {out: what hook.RunAnswer made to print, first_runs: the first-use runs it planned, left out when none}; a
   panic answers 500 (the client logs it, does not fall back).
