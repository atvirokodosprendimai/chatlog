// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "strings"

// AgentPrefix is the queue prefix of a fleet agent's pushes: agent/<name>.
const AgentPrefix = "agent/"

// CoordNotePrefix is the key prefix of the note that names the session coordinating an agent: fleet/coord/<name> holds
// the coordinator's session id.
const CoordNotePrefix = "fleet/coord/"

// DeliverIn is the queue prefix of a line that passed the prefix and project checks, the session id the agent's
// coordinator note holds ("" when there is none), this session's own id ("" when the server does not know it) and the
// SessionStart source the coordinator session began with ("" when unknown).
type DeliverIn struct{ Prefix, Coord, Own, CoordBorn string }

// DeliverOut says whether the line goes to this session, and if not, why.
type DeliverOut struct {
	Send bool
	Skip string
}

// Deliver decides an agent/<name> line by its coordinator: only the session the note names gets it. Every doubt sends
// (no coordinator recorded, own session unknown, a prefix that is not an agent's), so a push is never lost.
func Deliver(in DeliverIn) DeliverOut {
	name, ok := agentName(in.Prefix)
	coord, own := strings.TrimSpace(in.Coord), strings.TrimSpace(in.Own)
	if !ok || coord == "" || own == "" || strings.EqualFold(coord, own) {
		return DeliverOut{Send: true}
	}
	return DeliverOut{Skip: "agent " + name + ": coordinated by another session"}
}

// agentName is the agent a queue prefix names: the first segment after AgentPrefix (agent/x/y is x); ok is false for a
// prefix that is not under agent/ on a segment boundary or names no agent.
func agentName(prefix string) (name string, ok bool) {
	rest, found := strings.CutPrefix(prefix, AgentPrefix)
	if !found {
		return "", false
	}
	name, _, _ = strings.Cut(rest, "/")
	return name, name != ""
}
