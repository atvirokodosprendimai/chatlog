// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// ParseActorIn is the word of a note's actor parameter.
type ParseActorIn struct{ Word string }

// ParseActorOut is the actor the word names; OK is false for any other word.
type ParseActorOut struct {
	Actor string
	OK    bool
}

// ParseActor reads the actor parameter: any, main or sub, exactly; no other word, not even another case.
func ParseActor(in ParseActorIn) ParseActorOut {
	switch in.Word {
	case "any", "main", "sub":
		return ParseActorOut{Actor: in.Word, OK: true}
	}
	return ParseActorOut{}
}

// ActorActsIn is a note's actor and the agent id of the event ("" for the main thread's).
type ActorActsIn struct{ Actor, AgentID string }

// ActorActsOut says whether the note acts on the event.
type ActorActsOut struct{ Acts bool }

// ActorActs decides whether a note acts for the caller: "" and any: always; main: only with no agent id; sub: only with
// one. Any other word (Parse never lets one through) does not act.
func ActorActs(in ActorActsIn) ActorActsOut {
	switch in.Actor {
	case "", "any":
		return ActorActsOut{Acts: true}
	case "main":
		return ActorActsOut{Acts: in.AgentID == ""}
	case "sub":
		return ActorActsOut{Acts: in.AgentID != ""}
	}
	return ActorActsOut{}
}
