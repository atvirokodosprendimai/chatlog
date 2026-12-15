# system/: roles and texts kept in memory, not in code

Up: index.md

Why: chatlog is general purpose. Every user lays out their notes their own way (hook notes under `hook/` or `hooks/`, a
shelf of state that goes old or none). The code names none of it: it knows ROLES, and memory says which prefix, list or
word plays each role. The texts chatlog shows are notes too. A fresh store works with no note: every role and text has
a plain general default.

```
pipe: kv notes under global/system/  ->  system.Resolve (pure: notes in, roles out)  ->  roles.Prefix("hooks"), roles.List("stale"), roles.Text("name", vars)
```

- A role is ONE global note `system/<role>` = its value; one key, so one holder. No note, or a value that does not
  parse for the role's kind, reads the role's general default (never zero). When two single-prefix roles would read one
  prefix, the earlier role in the table keeps it and the later reads its default (or none), with a warning.
- Set a role, or several at once, with one `kv_write` (one transaction; `if_value` / `if_absent` for a careful move):
  `{"set":{"global/system/hooks":"hooks/","global/system/stale":"state/ todo/"}}`. Delete the note to get the default
  back. A user's whole vocabulary is a seed: lines of `kv_write` arguments, applied in turn. Moving a role moves no note.
- Kinds: `prefix` (one key prefix ending in `/`), `prefixes` and `words` (split by spaces), `word`, `duration` (`12h`,
  `2d`), `pattern` (a Go regular expression). `-` is none, for a list, a pattern or a role marked optional.
- A text is the note `system/text/<name>`: its body (at most 8 KiB), else its value; no note, the text table's default.
  Vars `{name}` or `{name:source}` (the source says where the value comes from) are filled in one pass by the one
  `system.Fill`; a var the caller has not stays as written; `{{` and `}}` are a literal brace. The hook notes'
  `{count}` and `{key}` are this Fill.
- Code reads roles through `internal/system` only: the server with `api.System(ctx, store)`, a socket client with
  `api.Client.SystemRoles(ctx, project)` (the plain kv read of `global/system/`); a zero `system.Roles` reads every
  default. `system/`, `lock/` and `global/` are fixed names of the store, not roles.

## The roles

| role | kind | optional | default | what reads it |
|---|---|---|---|---|
| hooks | prefix | | `hook/` | hook notes `on/`, gates `gate/`, score marks `score/`, checks `check/`, prompt lines `prompt/`, digests `digest/`, the near-lookup switch `rel`, the channel knowledge window `channel/knowledge/window` |
| wake | prefix | | `wake/` | the wake list (global form: `global/` + wake) |
| situations | prefix | | `situation/` | situation notes `<g>`, their owed-wake keys `<g>/armed` and `<g>/done`, the prefix a wake list note may not use |
| cursor | prefix | | `cursor/` | a named session's cursor note |
| stale | prefixes | | `-` | notes that go old: marked stale after `stale_after`, swept by `chatlog kv sweep` |
| records | prefixes | | `-` | under a `stale` prefix but never old (what was done) |
| stale_after | duration | | `12h` | the age a `stale` note goes old |
| knowledge | prefixes | | `-` | knowledge pushed to live sessions, the write-time near lookup, notes printed whole beside a situation, the act gate's recall shelves, near links in a write's answer |
| tools | prefix | yes | `-` | the shelf of tool notes pushed as knowledge |
| knowledge_solved | prefixes | | `-` | knowledge prefixes pushed to live sessions only once a `solved_by` edge leads out of the note (roles_wake.go); a solved_by link added later pushes the note then |
| lasting | prefixes | | `-` | notes ranked as lasting in search (slow age decay) |
| wake_shelves | prefixes | | `-` | the shelves a compact wake digest weighs |
| library | prefixes | | `-` | shelves of library lines the prompt piece may print |
| recall_skip | prefixes | | `-` | shelves the prompt recall leaves out |
| scope | prefix | yes | `-` | the prefix of the scope node keys (`<scope><name>`): a note linked to one reaches only a session whose wake follows that node |
| scope_edge | word | | `applies_to` | the link from a note to its scope node |
| channel | prefixes | | `-` | the queue prefixes the channel sends (a flag or env still overrides) |
| autolink | prefixes | | `-` | the prefixes `chatlog kv autolink` links |
| link_never | prefixes | | `-` | prefixes autolink and --similar never link to |
| repeat_word | word | yes | `repeats` | the word in a value that makes autolink link a repeated mistake to its earlier one |
| stem_suffix | pattern | | `-` | a key suffix autolink strips to find a note's family |
| superseded_word | word | yes | `SUPERSEDED` | a value starting with it gets a supersedes edge |
| owner_by | word | | `owner` | the `by` value of a link the owner stated (ranked first) |
| uses_key | word | | `uses` | the note that makes a project's reads reach another project |
| gate_helper | word | yes | `-` | the agent type the act gate counts as a recall |
| gate_helpers | words | | `-` | the agent types the act gate lets through |
| agent_suffix | word | yes | `-` | the suffix added to an agent profile's project name |
| library_legend | prefix | yes | `-` | the prefix of a situation's linked key that names a library (`<legend><n>` brings every note under `<library><n>/`); none: a key `<library><n>` names it |
| scores | prefix | | `score/` | the shelf `chatlog score` writes a session's score under |
| score_marks | pattern | | an English pattern (`again`, `wrong`, `i said`) | the correction marks `chatlog score` counts when no `score/marks` note under the hooks prefix sets them |
| score_skip | pattern | | `^<task-notification>\|^\[subagent hand-back\]\|^another claude session\|^<agent-message\|^$` | the prompt lines `chatlog score` does not count, and the prompts the attention hook does not take as the person's, when no `score/skip` hook note sets them |
| gate_tool_extra | pattern | | `-` | one more alternative the wake and act gates add to their default tool pattern |
| gate_bash_extra | pattern | | `-` | one more alternative the wake and act gates add to their default bash pattern |
| first_tools | prefix | yes | `-` | the registry of the first-use help (hooks.md, First-use help): a note under it names a tool's command word; the hook plans its help once for a session and agent, the `chatlog hook` client runs it on the caller's host and adds it to the call's answer; none: the piece reads nothing |

Texts of the hook part (default `""` means the line is off until a note gives it):

| text | accepts | default says |
|---|---|---|
| context-checkpoint | `{meter}` | at the sleep share: the context line and a plain checkpoint request |
| situation-call | `{situations}` | the situations a tool call fits, with their moves and rules |
| check-unwritten | `{tools}` | `""`: a turn that changed state with no note written is not reported |
| check-unrecalled | | `""`: a short prompt answered without a recall is not reported |
| gate-wake | `{owed} {pct} {below} {done_key} {tool} {off_key}` | the wake gate's refusal; `{done_key}` is `<situations><g>/done` |
| gate-act, gate-recall | `{scouts} {off_key}` | the act and recall gates' refusals |
| gate-look-note, gate-look-deny | `{gate} {n} {scouts} {scout_key} {off_key}` | the look gates' reminder and refusal |
| clear-command | | `/clear`: typed into the pane when hooks.compact is clear |
| resume-command | `{name}` | `""`: nothing is typed after the clear or by `session start --wake` |
| compact-refused, compact-blocked | `{key} {fresh}`, `{typed}` | compact-now's refusal and the PreCompact block reason |
| compact-command | | `/compact`: typed into the pane by the Stop that finds a compact-now marker; like clear-command, a note that ends in `;` or holds a line break is refused only when it is typed (the Stop logs it and keeps the marker) |
| compact-queued | `{name} {compact} {typed}` | compact-now's answer when the marker is left: what is typed when the turn ends, and what hooks.compact clear types instead |

Texts: each part names its texts in the text table of `internal/system`; every default is plain general English.

Texts of the wake part (internal/system/roles_wake.go), one table per package:

internal/wake:

| text | accepts | what shows it |
|---|---|---|
| wake-done-reminder | `{done_key}` (situations role + `<g>/done`) | the last line of the wake outline and dump when no owed situation was found: the key that ends the wake |
| wake-not-done | `{source} {since} {dir} {done_key}` (the hook source cut and cleaned, RFC 3339 UTC, the dump dir quoted, situations role + `<g>/done`) | the prompt line of an owed wake: the command that loads and the key that ends it |
| wake-more-owed | `{n} {prefix}` (situations role) | the line after the first owed wakes named on a prompt: how many more and where to look |

internal/kvtool:

| text | accepts | what shows it |
|---|---|---|

internal/mcpserver:

| text | accepts | what shows it |
|---|---|---|
| mcp-instructions | | the MCP server's instructions at initialize, after the fixed first statement; `chatlog instructions --core` shows the default |
| mcp-chat_search | | the chat_search tool's description |
| mcp-chat_get | | the chat_get tool's description |
| mcp-chat_archive | | the chat_archive tool's description |
| mcp-chat_status | | the chat_status tool's description |
| mcp-chat_tail | | the chat_tail tool's description |
| mcp-kv_read | `{stale}` (built from the roles stale, records, stale_after) | the kv_read tool's description |
| mcp-kv_search | | the kv_search tool's description (recommends `queries`) |
| mcp-kv_write | `{body_max}` (the store's body limit) | the kv_write tool's description |
| mcp-kv_link | `{predicates}` `{advice}` `{by}` (the store's link words) | the kv_link tool's description |
| mcp-kv_queue | `{ops}` (the queue's operations) | the kv_queue tool's description |

internal/channel, internal/knowpush:

| text | accepts | what shows it |
|---|---|---|

The store's texts: `link-advice` (how many links and which: the kv_link MCP text and `chatlog kv link --help`; no var).
The cmd texts: `instructions-intro` ({cursor}), `instructions-notes` ({stale}, {stale_after}), `instructions-recall`
({lasting}), `instructions-hooks` ({hooks}, {situations}, {wake}) — `chatlog instructions` prints them in that order with
the core rules after the first, a blank line between; `skill` (the SKILL.md `chatlog install` writes, chatlog's marker
added at its end; no var); `wake-not-cleared` (opens the refusal of `chatlog wake done`; no var); `machine-prefixes`
(one text prefix a line that marks a transcript's user entry as another harness's, beside Claude Code's own; default
empty; read by the ingester once per scan pass). The CLI reads the roles from the server on the socket, else from the data
dir's store, else every default (said on stderr).
The store reads its own `system/` notes once per call that needs a role (a kv read, a link, a rank, a write's near
lookup): no cache.
Sizes (a value's soft 200 and hard 500 bytes, a body's 8 KiB, a key's 5 segments) are general store defaults, not roles.

PROMISE: a role always resolves (its note, else its default); no two single-prefix roles resolve to one prefix;
Resolve and Fill are pure. DEFERRED: per-project roles (a project's own `system/` notes are ignored); checking a value
on write (a bad value reads the default and warns); a text longer than one body; the MCP server reads the roles and
texts at start, so a change to `system/` shows in its tool texts after a restart.
