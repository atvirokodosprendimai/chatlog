// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"path"
	"regexp"
	"strings"
)

// ActRecallLine opens the line the act gate's autorecall injects (internal/gate/autorecall_words.md).
const ActRecallLine = "memory (act gate recall): "

// agentID is the shape of a subagent's id that may name a file: nothing that could climb out of the subagents directory.
var agentID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ActorIn is the hook's transcript paths and the id of the subagent that makes the call ("" for the main thread).
type ActorIn struct{ AgentID, TranscriptPath, AgentTranscriptPath string }

// ActorOut is the transcript of whoever makes the call and whether that is a subagent.
type ActorOut struct {
	Path  string
	Agent bool
}

// Actor is the transcript of whoever makes the call: the subagent's own when the call is a subagent's (the hook is given
// the main session's), else the main one. Path is "" when a subagent's own cannot be named: its gates then pass, rather
// than judge it by the main thread's turn.
func Actor(in ActorIn) ActorOut {
	if in.AgentID == "" {
		return ActorOut{Path: in.TranscriptPath}
	}
	if in.AgentTranscriptPath != "" {
		return ActorOut{Path: in.AgentTranscriptPath, Agent: true}
	}
	if in.TranscriptPath == "" || !agentID.MatchString(in.AgentID) {
		return ActorOut{Agent: true}
	}
	return ActorOut{Path: path.Join(strings.TrimSuffix(in.TranscriptPath, ".jsonl"), "subagents", "agent-"+in.AgentID+".jsonl"), Agent: true}
}

// UsedPctIn is the tokens the context holds and the window it fits in.
type UsedPctIn struct{ Used, Window int }

// UsedPctOut is the percent of the window used, -1 when there is no usage or no window.
type UsedPctOut struct{ Pct int }

// UsedPct is the percent of the context the main thread holds, -1 when the transcript has no usage yet.
func UsedPct(in UsedPctIn) UsedPctOut {
	if in.Used <= 0 || in.Window <= 0 {
		return UsedPctOut{Pct: -1}
	}
	return UsedPctOut{Pct: in.Used * 100 / in.Window}
}

// RecallPrefixesIn is the knowledge role's shelves and the tools shelf ("" when none).
type RecallPrefixesIn struct {
	Knowledge []string
	Tools     string
}

// RecallPrefixesOut are the shelves the act gate's autorecall searches; none: every shelf.
type RecallPrefixesOut struct{ Prefixes []string }

// RecallPrefixes are the shelves the act gate's autorecall searches: the knowledge role's and the tools shelf.
func RecallPrefixes(in RecallPrefixesIn) RecallPrefixesOut {
	p := append([]string(nil), in.Knowledge...)
	if in.Tools != "" {
		p = append(p, in.Tools)
	}
	return RecallPrefixesOut{Prefixes: p}
}

// RecallLineIn is whether a search answered, the reasons the ones that did not give (first one said), and the keys picked.
type RecallLineIn struct {
	Answered bool
	Reasons  []string
	Keys     []string
}

// RecallLineOut is the one line the act gate's autorecall injects.
type RecallLineOut struct{ Line string }

// RecallLine says what the autorecall found: not searched (and why), none found, or the keys.
func RecallLine(in RecallLineIn) RecallLineOut {
	if !in.Answered {
		reason := "no words in the action"
		if len(in.Reasons) > 0 {
			reason = Clip(in.Reasons[0], 100)
		}
		return RecallLineOut{Line: ActRecallLine + "not searched (" + reason + ")"}
	}
	if len(in.Keys) == 0 {
		return RecallLineOut{Line: ActRecallLine + "none found for this action"}
	}
	return RecallLineOut{Line: ActRecallLine + strings.Join(in.Keys, " ")}
}
