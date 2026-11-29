# internal/hermes: words before code

Up: ../../docs/index.md

## Intent
Hermes Agent keeps its own conversations in a SQLite file (`$HERMES_HOME/state.db`, tables `sessions` and `messages`).
chatlog reads that file, read-only, the way it reads Claude Code transcripts: from where it was left, safe to repeat,
redacted, so each Hermes exchange becomes a normal chatlog exchange that `chat_search` and the wake digest see.

pipe: state.db (READ, ro) -> hermes.Reader (rows) -> hermes.Build (pure: rows -> exchanges) -> ingest.ToRow -> store.Apply (one writer)

## Invariants
- The Hermes file is never written: it is opened `mode=ro` with `query_only`, through the WAL as a reader; a lock held by
  Hermes is waited for at most the busy timeout (200 ms by default) and then the pass skips the file and retries at the next.
- No read holds a transaction across passes: each statement is its own short read; a batch is at most 2000 message ids.
- One exchange = a user message and every message after it up to the next user message of the same session.
- The cursor of a file is the highest message id read (ReadTo); the cursor of a session is the id its next read starts
  from: the opening id of its last, still open exchange. Rows and the session cursor commit in one transaction.
- An exchange's uuid is `hermes:` + the message_uid of its user message (`hermes:<session>:<id>` when it has none), so a
  re-read replaces, never doubles.
- Every text goes through redact.String; a tool call naming a dotenv file keeps only the name, and its output is dropped.
- Rows Hermes hides as rewound (active = 0 and compacted = 0) are not read.

## The code in plain English

- A tool row's content is read up to ToolOutputMax (32768) characters, the cut marked: an open exchange is read whole
  again at every pass, and that must stay bounded. HermesBatch (a field, for tests) can set the batch below 2000.
- The server's /info lists a file only after a pass read it to the end (HermesRead), so the provider stops its own turn
  notes only for a file that is really read.
### Build(in BuildIn) BuildOut (build.go), pure
1. Walk the messages in the order given (ascending id).
2. If a message's role is "user" and it is not a compression summary: if an exchange is open, finish it (its last text
   part becomes the answer), mark it closed and add it to Closed; then open a new exchange: uuid from message_uid
   (or session:id), session, cwd, source, offset = the message id, time = end = the message time, words = the redacted text.
3. If a message's role is "user" and it is a compression summary: add it as a Machine part of the open exchange.
4. If the role is "assistant": a non-empty text becomes a Text part; each entry of tool_calls becomes a ToolCall part with
   its name, its input (the "command" field when the arguments hold one, else the arguments), its id, its time. When the
   input names a dotenv file the text is replaced by "[touches NAMES: content not recorded]" and the id is remembered.
5. If the role is "tool": the call with the same id gets its duration (the tool's time minus the call's time, only when
   later); a ToolOutput part is added, its text the content, or "[a dotenv file: content not recorded]" for a remembered id.
6. Any other role (system) is passed over. A part that comes before the first user message is dropped (no exchange is open).
7. Every part text is redacted; the exchange's end becomes the part's time; parts of an exchange keep their order.
8. At the end: the last exchange is Open, marked closed when the session has ended; it stays where the next read starts,
   so a row Hermes writes into it later rebuilds it whole.
9. Next is the opening id of Open when there is one, else the last message id + 1, else (no messages) From.

### Reader (db.go)
- Open: the DSN `file:<path>?mode=ro&_pragma=busy_timeout(<ms>)&_pragma=query_only(1)`, one connection; a ping proves it.
- Changes(After, Max): Hi = the largest of the first Max ids greater than After (0 when none); Sessions = the distinct
  session ids of messages with After < id <= Hi.
- Session(id): source, cwd (git_repo_root when cwd is empty), and whether ended_at is set.
- Messages(session, From, To): the rows with From <= id <= To of that session, active or compacted, by id.
