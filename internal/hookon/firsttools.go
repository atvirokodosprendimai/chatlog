// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The first-use help (firsttools_words.md): three pure steps, Plan, Decide and Say, in internal/hookon/domain; the
// client of the hook runs the help between Decide and Say on its own host (internal/helprun), the server never starts a
// program.

// The domain's values, under the names callers use.
type (
	// Use is one registered tool the call runs as a command name.
	Use = domain.Use
	// PlanOut is the tools the call uses, their counter keys, and the registry notes or lines skipped.
	PlanOut = domain.PlanOut
	// DecideIn is a plan, the counts of its keys read before any write, and whether the call was refused.
	DecideIn = domain.DecideIn
	// Run is one help of a tool to run.
	Run = domain.Run
	// Row is one HookOn row: tool first/<name>, input run|count key=<hash>.
	Row = domain.Row
	// DecideOut is what to run, the counter moves to write first, and one row per tool moved.
	DecideOut = domain.DecideOut
	// Result is one help line run: the tool, its argv, and what came of it.
	Result = domain.Result
	// SayOut is the text for the call's context.
	SayOut = domain.SayOut
)

// NotHelp is why a client does not run a planned argv that is not in the help shape (HelpArgs).
const NotHelp = domain.NotHelp

// PlanIn is one Bash call and the registry of first-use tools (firsttools_words.md, "Plan").
type PlanIn struct {
	Registry []store.KV // the notes under Prefix, with their bodies
	Prefix   string     // the registry's prefix, "tools/": a note is <prefix><name>
	Command  string     // the call's command
	Session  string     // the session id, "" none
	Agent    string     // the agent id, "" for the main thread
}

// Plan finds the registered tools a call runs (firsttools_words.md, "Plan"); the command's simple commands are read by
// internal/shellwords and the rest is the domain's.
func Plan(in PlanIn) PlanOut {
	return domain.Plan(domain.PlanIn{Registry: entriesOf(in.Registry), Prefix: in.Prefix, Commands: commandsOf(in.Command),
		Session: in.Session, Agent: in.Agent})
}

// HelpArgs says whether the words after a program are in the help shape (domain.HelpArgs).
func HelpArgs(args []string) bool { return domain.HelpArgs(args) }

// Decide says what a call's plan runs and counts (domain.Decide).
func Decide(in DecideIn) DecideOut { return domain.Decide(in) }

// SayIn is the results of one call's runs and the one cap for the whole text (0: the hooks' default cap).
type SayIn struct {
	Results []Result
	Cap     int
}

// Say is the text of a call's runs (firsttools_words.md, "The run (the port) and Say"), cut at the one cap.
func Say(in SayIn) SayOut {
	limit := in.Cap
	if limit <= 0 {
		limit = config.DefaultMaxField
	}
	return domain.Say(domain.SayIn{Results: in.Results, Cap: limit})
}

// FirstToolsKey is the counter key of a tool's word for a session and an agent (firsttools_words.md, "Plan", 4).
func FirstToolsKey(session, agent, word string) string {
	return domain.FirstToolsKey(session, agent, word)
}
