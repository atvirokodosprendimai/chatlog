// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// The roles and texts of the hook part (see parts.go): a row a part needs beyond coreRoles goes here.
var (
	hookRoles = []Role{
		{Name: "library_legend", Kind: KindPrefix, Default: None, Optional: true, Reads: "the prefix of a situation's linked key that names a library (none: a library prefix itself)"},
		{Name: "scores", Kind: KindPrefix, Default: "score/", Reads: "the shelf chatlog score writes a session's score under"},
		{Name: "score_marks", Kind: KindPattern, Default: `(^|[^a-z])(again|wrong|i said|not what i)([^a-z]|$)`, Reads: "the correction marks chatlog score counts when no score note sets them"},
		{Name: "score_skip", Kind: KindPattern, Default: `^<task-notification>|^\[subagent hand-back\]|^another claude session|^<agent-message|^$`, Reads: "the prompt lines chatlog score and the attention hook do not count when no score note sets them"},
		{Name: "gate_tool_extra", Kind: KindPattern, Default: None, Reads: "one more alternative the wake and act gates add to their default tool pattern (a write tool of one setup)"},
		{Name: "gate_bash_extra", Kind: KindPattern, Default: None, Reads: "one more alternative the wake and act gates add to their default bash pattern (a write command of one setup)"},
		{Name: "first_tools", Kind: KindPrefix, Default: None, Optional: true, Reads: "the registry of the first-use help: a note under it names a tool's command word, and the hook runs that tool's help line once for a session and adds it to the call's answer"},
	}
	hookTexts = []Text{
		{Name: "context-checkpoint", Accepts: []Var{{"meter", "the context line"}}, Default: "CHECKPOINT: {meter} Write down where the work stands (what is being done, what is open, what waits on someone) before going on."},
		{Name: "situation-call", Accepts: []Var{{"situations", "the situations a tool call fits"}}, Default: "situation recognised (its move, then its rules by key): {situations}"},
		{Name: "check-unwritten", Accepts: []Var{{"tools", "the changing calls of the turn"}}, Default: ""},
		{Name: "check-unrecalled", Default: ""},
		{Name: "gate-wake", Accepts: []Var{{"owed", "the owed situations"}, {"pct", "context used"}, {"below", "the gate's below"}, {"done_key", "the done key of the first owed"}, {"tool", "the call"}, {"off_key", "the gate's on note"}}, Default: "chatlog gate wake: the wake is owed ({owed}; context {pct}% < {below}%): run chatlog wake --dump and read it, then write {done_key} (or run chatlog wake done). Reads pass; this {tool} call waits for the wake ({off_key} = off turns this gate off)."},
		{Name: "gate-act", Accepts: []Var{{"scouts", "the gate's agent types"}, {"off_key", "the gate's on note"}}, Default: "chatlog gate act: recall first in this turn (search the history and the notes for the subject), then this action ({off_key} = off turns this gate off)."},
		{Name: "gate-recall", Accepts: []Var{{"scouts", "the gate's agent types"}, {"off_key", "the gate's on note"}}, Default: "chatlog gate recall: the prompt asks a question and this turn made no recall. Recall first, check the answer against it, then answer again ({off_key} = off turns this gate off)."},
		{Name: "gate-look-note", Accepts: []Var{{"gate", "look or lookmcp"}, {"n", "the lookup's number"}, {"scouts", "the gate's agent types"}, {"scout_key", "the gate's agent note"}, {"off_key", "the gate's on note"}}, Default: "chatlog gate {gate}: lookup #{n} this turn by hand; the next one is refused unless an agent of a type {scout_key} names runs first ({off_key} = off turns this gate off)"},
		{Name: "gate-look-deny", Accepts: []Var{{"gate", "look or lookmcp"}, {"n", "the lookup's number"}, {"scouts", "the gate's agent types"}, {"scout_key", "the gate's agent note"}, {"off_key", "the gate's on note"}}, Default: "chatlog gate {gate}: lookup #{n} this turn by hand: run an agent of a type {scout_key} names first ({off_key} = off turns this gate off)"},
		{Name: "compact-command", Default: "/compact"},
		{Name: "compact-queued", Accepts: []Var{{"name", "the session name"}, {"compact", "the compact command (the text compact-command)"}, {"typed", "the clear commands joined by \" and \""}}, Default: "compact-now: queued for {name}: when this turn ends, {compact} (with hooks.compact clear: {typed} instead)"},
		{Name: "clear-command", Default: "/clear"},
		{Name: "resume-command", Accepts: []Var{{"name", "the session name"}}, Default: ""},
		{Name: "compact-refused", Accepts: []Var{{"key", "the cursor note"}, {"fresh", "the freshness window"}}, Default: "compact-now: refused: {key} was not written in the last {fresh}; write it (where the work stands and the next step), then run this again"},
		{Name: "compact-blocked", Accepts: []Var{{"typed", "the commands typed next"}}, Default: "compaction blocked by chatlog (hooks.compact clear): {typed} follow; write down where the work stands now"},
	}
)
