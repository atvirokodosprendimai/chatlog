// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// agentID is the shape of a subagent's id that may name a file: nothing that could climb out of the subagents directory.
var agentID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// actorTranscript is the transcript of whoever makes the call: the subagent's own when the call is a subagent's (the
// hook is given the main session's), else the main one. "" when a subagent's own cannot be named: its gates then pass,
// rather than judge it by the main thread's turn.
func actorTranscript(in Input) (path string, agent bool) {
	if in.AgentID == "" {
		return in.TranscriptPath, false
	}
	if in.AgentTranscriptPath != "" {
		return in.AgentTranscriptPath, true
	}
	if in.TranscriptPath == "" || !agentID.MatchString(in.AgentID) {
		return "", true
	}
	return filepath.Join(strings.TrimSuffix(in.TranscriptPath, ".jsonl"), "subagents", "agent-"+in.AgentID+".jsonl"), true
}

// turnOf reads the actor's turn. A main transcript that is not there is no turn; a subagent's that is not there is no turn
// too (its gates pass), and the error says so, for the log: a wrong path must not pass in silence.
func turnOf(in Input) (know.TurnOut, error) {
	p, agent := actorTranscript(in)
	if p == "" {
		if agent {
			return know.TurnOut{}, fmt.Errorf("subagent %q: its own transcript cannot be named, its gates pass", in.AgentID)
		}
		return know.TurnOut{}, nil
	}
	t, err := know.TurnOf(know.TurnIn{Path: p, Agent: agent})
	if errors.Is(err, fs.ErrNotExist) {
		if agent {
			return know.TurnOut{}, fmt.Errorf("subagent transcript %s is not there, its gates pass", p)
		}
		return know.TurnOut{}, nil
	}
	return t, err
}

// usedPct is the percent of the context the main thread holds, -1 when the transcript has no usage yet.
func (d Deps) usedPct(in Input) (int, error) {
	if in.TranscriptPath == "" {
		return -1, nil
	}
	used, err := know.Used(in.TranscriptPath)
	if errors.Is(err, fs.ErrNotExist) {
		return -1, nil
	}
	if err != nil || used <= 0 {
		return -1, err
	}
	return used * 100 / d.Config.Hooks.Window(), nil
}

// preGates answers the PreToolUse gates the notes kvs turned on (kvs: the call's read of sit/ and hook/gate/). A call no
// gate looks at reads nothing more; one that a gate looks at reads only what that gate needs.
func (d Deps) preGates(ctx context.Context, in Input, kvs []store.KV) (gate.Decision, error) {
	g := gate.Parse(gate.ParseIn{KVs: kvs}).Gates // a bad note is named at the next prompt
	if !g.AnyPre() {
		return gate.Decision{}, nil
	}
	sub := in.AgentID != ""
	call := gate.CallIn{Tool: in.ToolName, Input: in.ToolInput, ToolUseID: in.ToolUseID, UsedPct: -1, Subagent: sub}
	needTurn, needPct, needOwed := g.Needs(in.ToolName, in.ToolInput, sub)
	var errs []error
	if needOwed {
		owed, err := wake.OwedWith(ctx, d.Store, kvs)
		errs = append(errs, err)
		for _, a := range owed {
			call.Owed = append(call.Owed, a.Group)
		}
	}
	if needPct && (len(call.Owed) > 0 || len(g.Look) > 0) {
		pct, err := d.usedPct(in)
		errs = append(errs, err)
		call.UsedPct = pct
	}
	if needTurn {
		t, err := turnOf(in)
		errs = append(errs, err)
		call.Turn, call.HasTurn = t.Turn, t.OK
	}
	return g.PreToolUse(call), errors.Join(errs...)
}

// stopGates answers the Stop gates: a reason to block the turn's end, or "".
func (d Deps) stopGates(ctx context.Context, in Input) (string, error) {
	kvs, err := d.kv(ctx, in, gate.Prefix)
	if err != nil {
		return "", err
	}
	g := gate.Parse(gate.ParseIn{KVs: kvs}).Gates
	if g.Recall == nil || in.StopHookActive {
		return "", nil
	}
	t, err := turnOf(in)
	return g.Stop(gate.StopIn{Turn: t.Turn, HasTurn: t.OK, StopHookActive: in.StopHookActive}), err
}
