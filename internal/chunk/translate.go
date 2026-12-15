// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package chunk

import (
	"github.com/atvirokodosprendimai/chatlog/internal/chunk/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// toKind maps the transcript's step kind to the domain's; a kind the domain does not know is read as assistant text.
func toKind(k transcript.PartKind) domain.Kind {
	switch k {
	case transcript.ToolCall:
		return domain.ToolCall
	case transcript.ToolOutput:
		return domain.ToolOutput
	case transcript.Machine:
		return domain.Machine
	}
	return domain.Text
}

// toPart carries every field of a step that the domain reads.
func toPart(p transcript.Part) domain.Part {
	return domain.Part{Kind: toKind(p.Kind), Name: p.Name, Text: p.Text, Time: p.Time, Took: p.Took, Error: p.Error}
}

// toDomain maps a transcript exchange to the domain's: the words, the agent, the answer and the steps in order.
func toDomain(e transcript.Exchange) domain.Exchange {
	d := domain.Exchange{Words: e.Words, Agent: e.Agent, Answer: e.Answer}
	if len(e.Parts) > 0 {
		d.Parts = make([]domain.Part, len(e.Parts))
		for i, p := range e.Parts {
			d.Parts[i] = toPart(p)
		}
	}
	return d
}
