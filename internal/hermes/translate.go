// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hermes

import (
	"github.com/atvirokodosprendimai/chatlog/internal/hermes/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// toDomain maps a session's rows to the domain's input. The calls of an assistant row are read here, and the one that
// names a dotenv file carries its replacement text: redact is a sibling the domain does not import.
func toDomain(in BuildIn) domain.BuildIn {
	msgs := make([]domain.Message, len(in.Messages))
	for i, m := range in.Messages {
		d := domain.Message{ID: m.ID, Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID, UID: m.UID, Time: m.Time, Summary: m.Summary}
		if m.Role == "assistant" {
			d.Calls = calls(m.ToolCalls)
		}
		msgs[i] = d
	}
	return domain.BuildIn{Source: in.Source, Session: domain.Session{ID: in.Session.ID, Cwd: in.Session.Cwd, Ended: in.Session.Ended},
		From: in.From, Messages: msgs, DotenvOutput: redact.DotenvOutput}
}

// calls reads the tool_calls column and marks each call whose input names a dotenv file.
func calls(raw string) []domain.Call {
	cs := domain.Calls(domain.CallsIn{Raw: raw}).Calls
	for i := range cs {
		if names := redact.DotenvNames(cs[i].Input); len(names) > 0 {
			cs[i].Dotenv = redact.DotenvCall(names)
		}
	}
	return cs
}

// toKind maps the domain's step kind to the transcript's.
func toKind(k domain.Kind) transcript.PartKind {
	switch k {
	case domain.ToolCall:
		return transcript.ToolCall
	case domain.ToolOutput:
		return transcript.ToolOutput
	case domain.Machine:
		return transcript.Machine
	}
	return transcript.Text
}

// fromDomain maps an exchange the domain built to the transcript's.
func fromDomain(e domain.Exchange) transcript.Exchange {
	t := transcript.Exchange{UUID: e.UUID, Session: e.Session, Cwd: e.Cwd, Source: e.Source, Offset: e.Offset, Time: e.Time,
		End: e.End, Words: e.Words, Closed: e.Closed}
	if len(e.Parts) > 0 {
		t.Parts = make([]transcript.Part, len(e.Parts))
		for i, p := range e.Parts {
			t.Parts[i] = transcript.Part{Kind: toKind(p.Kind), Name: p.Name, Text: p.Text, ID: p.ID, Time: p.Time, Took: p.Took}
		}
	}
	return t
}
