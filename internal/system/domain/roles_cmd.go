// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// The roles and texts of the cmd part (see parts.go): a row a part needs beyond coreRoles goes here.
var (
	cmdRoles []Role
	cmdTexts = []Text{
		{Name: "instructions-intro", Accepts: []Var{{"cursor", "role cursor"}}, Default: instructionsIntro},
		{Name: "instructions-notes", Accepts: []Var{{"stale", "role stale"}, {"stale_after", "role stale_after"}}, Default: instructionsNotes},
		{Name: "instructions-recall", Accepts: []Var{{"lasting", "role lasting"}}, Default: instructionsRecall},
		{Name: "instructions-hooks", Accepts: []Var{{"hooks", "role hooks"}, {"situations", "role situations"}, {"wake", "role wake"}}, Default: instructionsHooks},
		{Name: "skill", Default: skillDefault},
		{Name: "wake-not-cleared", Default: "wake not finished"},
		{Name: "machine-prefixes", Default: ""},
	}
)

// The general defaults of the cmd texts. `chatlog instructions` prints intro, the core rules, notes, recall and hooks,
// a blank line between each; skill is the SKILL.md chatlog install writes; wake-not-cleared opens the refusal of
// `chatlog wake done`; machine-prefixes is one text prefix a line that marks a user entry of a transcript as written by
// a harness, not typed by the person, beside Claude Code's own (internal/transcript).
const (
	instructionsIntro = "chatlog: the record of what the user and the assistant said and did, searchable.\n" +
		"\n" +
		"One exchange = the user's message, then the assistant's text, tool calls with output, and its answer.\n" +
		"`chatlog server` reads Claude Code transcripts into SQLite (and vectors, with an embedder) and opens a unix socket;\n" +
		"search, status and mcp only talk to that socket. The hooks send each event to the server (POST /hook) when one\n" +
		"answers, else write SQLite themselves.\n" +
		"\n" +
		"  chatlog install [--dry-run] [--uninstall]   wire the hooks and the MCP server into Claude Code / take them out\n" +
		"  chatlog doctor                              check the install\n" +
		"  chatlog hook EVENT                          what the hooks run (stdin: the event's JSON)\n" +
		"  chatlog session start|restore [NAME]        a named Claude Code session in tmux\n" +
		"  chatlog compact-now [NAME]                  queue /compact for this turn's end, only when the cursor note {cursor}NAME is fresh\n" +
		"  chatlog ingest --all | FILE...              read transcripts once, from where each was left\n" +
		"  chatlog server [--source DIR]... [--once]   ingest and serve (--once: ingest, embed, exit)\n" +
		"  chatlog search QUERY [--since] [--until] [--role user|assistant|any] [--repo] [--limit] [--json]\n" +
		"  chatlog status | events | export | forget\n" +
		"  chatlog mcp                                 stdio MCP server: the chat_* and kv_* tools\n" +
		"  chatlog call [TOOL] | --list                any MCP tool from a shell, by the server's own handlers: stdin NDJSON (the tool's arguments, or {\"tool\",\"args\"}), one JSON line out per line\n" +
		"  chatlog eval FILE                           score the retrieval variants\n" +
		"  chatlog wake [--dump DIR] | load FILE | done LINE   the wake list loaded whole, or the recovery digest without one\n" +
		"  chatlog kv link | autolink | sweep | inc | dec | get | lock | unlock | dump   keep the notes in order\n" +
		"  chatlog kv dump [--prefix P]... [--project X]  notes (head, body, expiry, out-edges) as lines chatlog call replays: kv dump --prefix x/ | chatlog call\n" +
		"  chatlog q push|claim|done|release|ls|read|ack|archive PREFIX ...   a kv prefix as a queue or a task list\n" +
		"  chatlog score SESSION | day [DATE]          corrections per prompt of a session; one day as a readable log\n" +
		"\n" +
		"Reading a search result:\n" +
		"  score    the reranker's when it ran (0..1), else the fused rank; compare within one result only\n" +
		"  id       the exchange; chat_get(id)\n" +
		"  User:    the user's words; \"to agent\" when typed into a subagent's window\n" +
		"  degraded a step that did not run and why: without it the result is complete\n" +
		"A hit is what was said at that time, not the state now: check it against the code.\n" +
		"\n" +
		"Project = the repository the session ran in, named by its root commit (a renamed folder is the same project);\n" +
		"chatlog project ls | alias PROJECT NAME names them. Notes (kv_*) belong to a project: a call sees its project's and\n" +
		"the global ones; a key written under global/ is global; project=\"*\" reads all. CHATLOG_PROJECT=<name> sets the\n" +
		"project of a call. Secrets are redacted best-effort, by shape: the data dir is private."

	instructionsNotes = "Origin: an exchange typed into a subagent's window is subagent, the rest main. chat_search and chat_tail read main\n" +
		"only; origin=subagent or all widens them. Archive: an archived row is kept but hidden from every read; chat_search\n" +
		"archive=true also searches it, chat_archive restores a row.\n" +
		"\n" +
		"Notes in detail (kv_*):\n" +
		"  key      at most 5 segments split by /, no spaces\n" +
		"  value    ONE line, an instruction and where its payload lies; over 200 bytes kept with a warning,\n" +
		"           over 500 the whole write is refused\n" +
		"  shadow   a set without global/ over a live global note hides it in this project: kept, with a warning\n" +
		"  history  a write never changes an old row: kv_read at=<RFC3339> shows the notes as they stood then\n" +
		"  stale    a key past its expires_at, or without one under the stale prefixes ({stale}) older than {stale_after},\n" +
		"           is marked stale: read the source again before saying it. kv_read stale=1 lists them\n" +
		"  expires  kv_write expires {\"<key>\": \"12h\" | \"7d\" | RFC3339}, optional for any key\n" +
		"  deleted  a delete is soft, the history stays: with_deleted=1 finds the note at its last value\n" +
		"  edges    kv_link add [{s, p, o}]: o a key or a pointer (<repo>@<sha>, chat:<id>, file:line, a URL); p one of (its\n" +
		"           inverse in brackets): affects (affected_by), blocked_by (blocks), decided_by (decides), applies_to\n" +
		"           (applied_by), supersedes (superseded_by), see_also, problem_of (has_problem), solved_by (solves; fixed_by\n" +
		"           is its older name, inverse fixes), uses (used_by), docs (docs_of). Link few and exact: a problem gets\n" +
		"           problem_of + solved_by, a rule decided_by + applies_to; 2-3 links per note, each one a recall would follow"

	instructionsRecall = "  find     kv_read keys/prefixes when you know the key; kv_search query when you know only the subject\n" +
		"  follow   kv_read follow=1 lists each key's edges; linked_to=<object> also reads every key linked to that object\n" +
		"  walk     kv_read follow=N (0..10) walks the edges both ways that far: {keys, reached}, each reached key once with\n" +
		"           its head, depth and via; then read the best of them whole\n" +
		"  inverse  inverse=1 also names each in-edge from the key's own side (supersedes as superseded_by)\n" +
		"  rank     kv_read follow=5 context=\"<what you look for>\" ranks the reached keys by fit, demoted softly by age\n" +
		"           (the lasting prefixes, {lasting}, slower); a superseded key ranks below every current one\n" +
		"  limit    kv_read limit=N caps a read: {keys, truncated, total}\n" +
		"  claim    kv_write if_absent [\"<key>\"] / if_value {\"<key>\": \"<expected>\"}: refused whole unless it holds\n" +
		"  long     kv_write body {\"<key>\": \"<text>\"} keeps a long text with its head in set; kv_read full=1 shows it\n" +
		"  look     kv_read keys_only=1 (no values); changed_since=1h|7d|RFC3339\n" +
		"  search   chat_search since/until (until exclusive), role user|assistant|any"

	instructionsHooks = "Notes the hooks apply (a new rule is a kv_write, never a code change):\n" +
		"  {hooks}prompt/<n>          one line, printed with every prompt\n" +
		"  {situations}<g>               \"what | move\", printed when the situation fires\n" +
		"  {situations}<g>/words/<n>     a regex over the prompt (case-insensitive): a match fires it\n" +
		"  {situations}<g>/sig/<n>       \"TOOLRX :: INRX\": a tool call that matches fires it before the call\n" +
		"  {situations}<g>/on/<n>        a regex over the SessionStart source: the event arms the situation, and every prompt\n" +
		"                             carries it until {situations}<g>/done is written, later than the arm\n" +
		"  {hooks}check/rule/<n>      \"TOOLRX :: INRX :: message\": a turn that made such a call is told message next prompt\n" +
		"  {hooks}gate/<name>         on | off: a gate that refuses a tool call or blocks a stop once (docs/gates.md)\n" +
		"  {hooks}digest/<kind>/<n>   a kv prefix the session-start digest of that kind reads besides its own\n" +
		"  global/{wake}file/<n>, prefix/<n>, follow/<n>, step/<n>   the wake list: what `chatlog wake` loads (docs/wake.md)\n" +
		"  patterns are Go RE2 (no lookahead); chatlog events lists what fired."

	skillDefault = "---\n" +
		"name: chatlog\n" +
		"description: Recall from and write to the chatlog history (the chatlog MCP server). Use it to find what was said or decided before, after a compaction or /clear, and whenever there is state, a decision or a lesson to note.\n" +
		"---\n" +
		"\n" +
		"# chatlog\n" +
		"\n" +
		"| Question | Call |\n" +
		"|---|---|\n" +
		"| what was said or done | chat_search with the user's own words, then chat_get id |\n" +
		"| the latest exchanges | chat_tail |\n" +
		"| a note you wrote | kv_read keys/prefixes, or kv_search query |\n" +
		"| keep state, a decision, a lesson | kv_write one line, a pointer to its payload |\n" +
		"| relate two notes | kv_link |\n" +
		"\n" +
		"A hit is what was said then, not the state now: check it before relying on it. `chatlog instructions` has the rest."
)
