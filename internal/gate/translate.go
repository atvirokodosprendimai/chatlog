// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package gate

import (
	"github.com/atvirokodosprendimai/chatlog/internal/gate/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

// The roles, the store, know's turn and the clip of tei are not pure, so the domain never sees them: these funcs map
// them into its In values, and hand it the few pure functions it needs as ports.

// configOf is the roles and the store's global prefix as the plain values the gates read.
func configOf(r system.Roles) domain.Config {
	return domain.Config{
		Hooks:        r.Prefix("hooks"),
		Helper:       r.Word("gate_helper"),
		Helpers:      r.List("gate_helpers"),
		ToolExtra:    r.Prefix("gate_tool_extra"),
		BashExtra:    r.Prefix("gate_bash_extra"),
		Situations:   r.Prefix("situations"),
		GlobalPrefix: store.GlobalPrefix,
	}
}

// portsOf is the pattern forms, the text of a call, the clip and the roles' texts the domain calls.
func portsOf(r system.Roles) domain.Ports {
	return domain.Ports{ToolRX: ToolRX, InputRX: InputRX, Text: know.ToolText, Clip: tei.Clip, Say: r.Text}
}

func kvsOf(kvs []store.KV) []domain.KV {
	out := make([]domain.KV, len(kvs))
	for i, kv := range kvs {
		out[i] = domain.KV{Key: kv.Key, Value: kv.Value}
	}
	return out
}

func turnOf(t know.Turn) domain.Turn {
	uses := make([]domain.Use, len(t.Uses))
	for i, u := range t.Uses {
		uses[i] = domain.Use{Name: u.Name, Input: u.Input, ID: u.ID}
	}
	return domain.Turn{Prompt: t.Prompt, Uses: uses}
}

func callOf(in CallIn) domain.CallIn {
	return domain.CallIn{Tool: in.Tool, Input: in.Input, Turn: turnOf(in.Turn), HasTurn: in.HasTurn, Owed: in.Owed, Session: in.Session,
		UsedPct: in.UsedPct, Subagent: in.Subagent, ToolUseID: in.ToolUseID, Seen: in.Seen}
}

func stopOf(in StopIn) domain.StopIn {
	return domain.StopIn{Turn: turnOf(in.Turn), HasTurn: in.HasTurn, StopHookActive: in.StopHookActive, Seen: in.Seen}
}
