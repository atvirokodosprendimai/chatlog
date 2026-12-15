// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package gate holds the memory-discipline gates: rules that refuse a tool call (PreToolUse) or the end of a turn (Stop)
// when the session skipped a step it owes: the wake, a recall before acting or answering, a helper agent instead of
// searching by hand. Every gate is off until a note turns it on (<hooks>gate/<name> = on, the hooks prefix a role of
// internal/system), and its thresholds and tool patterns are notes too (<hooks>gate/<name>/<param>), so a new rule is a
// kv_write. The agent types that count and the refusals' words are roles and texts. It is the thin shell: the decisions
// (what counts as a recall, which gate refuses, the lines told) are the pure T in internal/gate/domain; translate.go maps
// the notes, the roles and the transcript's turn into its In values. The hook package reads the notes and writes the
// answer.
package gate

import (
	"encoding/json"
	"regexp"

	"github.com/atvirokodosprendimai/chatlog/internal/gate/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// PrefixOf is where the gates' notes live: <hooks>gate/<name> turns one on, <hooks>gate/<name>/<param> tunes it.
func PrefixOf(r system.Roles) string { return domain.PrefixOf(r.Prefix("hooks")) }

// Prefix is PrefixOf the default roles, for callers that do not read the roles yet; they should move to PrefixOf.
var Prefix = PrefixOf(system.Roles{})

// The gates.
const (
	Wake    = domain.Wake    // PreToolUse: a changing call while the wake is owed and the context is still small
	Act     = domain.Act     // PreToolUse: the first changing call of a turn before any recall
	Look    = domain.Look    // PreToolUse: searching the files by hand, call after call, instead of a helper agent
	LookMCP = domain.LookMCP // PreToolUse: the same for chatlog's own lookups
	Recall  = domain.Recall  // Stop: a question answered with no recall in the turn
)

// Names lists the gates, for messages and the doctor.
var Names = domain.Names

// Params lists each gate's parameters, for the doctor and the instructions.
func Params(name string) []string { return domain.Params(name) }

// Gates is what the notes turned on, read. A gate that is off is nil. Any, AnyPre, On and Needs are the domain's.
type Gates struct {
	domain.Gates
}

// WakeGate refuses a changing call while a wake is owed and the context used is under Below percent: a session that
// loaded its wake list holds far more than that, so one under it has not woken.
type WakeGate = domain.WakeGate

// ActGate refuses the first changing call of a turn until the turn recalled (a recall tool or a scout agent); with
// AutoRecall it does not refuse: the first such call passes with the text to search (Decision.Recall), and the turn's
// later ones pass (autorecall_words.md).
type ActGate = domain.ActGate

// LookGate counts a turn's lookups by hand (a Bash command whose first line is a search, or a lookup tool): the Nth gets a
// reminder, every one after it is refused unless a scout ran in the turn. At or over High percent of the context N is NHigh.
type LookGate = domain.LookGate

// RecallGate blocks the end of a turn once when the prompt asked a question and the turn made no recall.
type RecallGate = domain.RecallGate

// ParseIn is the notes a hook read (any keys; only the gates' ones, under PrefixOf(Roles), are looked at) and the roles.
type ParseIn struct {
	KVs   []store.KV
	Roles system.Roles
}

// ParseOut is the gates turned on, and the keys that do not read (a pattern Go's regexp rejects, a number that is not
// one, an unknown gate or parameter), to be named at the next prompt.
type ParseOut struct {
	Gates Gates
	Bad   []string
}

// Parse reads the gates out of the notes. A gate whose parameter does not read stays off and its key is named in Bad: a
// gate built from half its notes could refuse what its owner never meant.
func Parse(in ParseIn) ParseOut {
	out := domain.Parse(domain.ParseIn{KVs: kvsOf(in.KVs), Config: configOf(in.Roles), Ports: portsOf(in.Roles)})
	return ParseOut{Gates: Gates{out.Gates}, Bad: out.Bad}
}

// ToolRX and InputRX are know's two pattern forms: a whole tool name, and an input read line by line, case-insensitive. A
// tool pattern is compiled alone first: a value that closes its own group would escape the whole-name wrapper. The hook
// notes (internal/hookon) compile their patterns with the same two.
func ToolRX(s string) (*regexp.Regexp, error) {
	if _, err := regexp.Compile(s); err != nil {
		return nil, err
	}
	return know.ToolPattern(s)
}

func InputRX(s string) (*regexp.Regexp, error) { return know.InputPattern(s) }

// CallIn is one tool call, before it runs, and what the hook knows around it.
type CallIn struct {
	Tool      string
	Input     json.RawMessage
	Turn      know.Turn // the actor's turn so far: the prompt and the calls before this one
	HasTurn   bool      // the transcript held the turn; a gate that needs it passes without
	Owed      []string  // the owed wake groups (<situations><g>/armed with no later done)
	Session   string    // the session segment of the owed wakes' done keys; "" the legacy per-project key
	UsedPct   int       // percent of the context used; -1 unknown
	Subagent  bool      // the call is a subagent's: its lookups never reach the main context
	ToolUseID string    // the call's id: the transcript may hold the call already, and it is not counted twice
	// Seen marks a text the gates emit with its seen count (the hook's port over the session transcript, read only when a
	// gate speaks; docs/hooks.md, "The seen count"); nil: the text as it is.
	Seen func(string) string
}

// Decision is what PreToolUse answers: Deny refuses the call with that reason; Context is a reminder beside it. Recall
// is the act gate's autorecall: the text the hook searches memory with before the call passes ("" for none).
type Decision = domain.Decision

// PreToolUse runs the PreToolUse gates in order (wake, act, look, lookmcp); the first refusal wins, reminders add up.
func (g Gates) PreToolUse(in CallIn) Decision { return g.Gates.PreToolUse(callOf(in)) }

// StopIn is a turn that ends.
type StopIn struct {
	Turn           know.Turn
	HasTurn        bool
	StopHookActive bool                // Claude Code says a Stop hook already blocked this turn: let it end
	Seen           func(string) string // as CallIn's: marks the refusal with its seen count; nil: as it is
}

// Stop answers the Stop gates: a reason to block the end of the turn, or "".
func (g Gates) Stop(in StopIn) string { return g.Gates.Stop(stopOf(in)) }

// RecalledIn is a turn (or a part of one) and what counts as a recall in it: a tool whose whole name Recall matches, or
// an agent of a type in Scouts.
type RecalledIn struct {
	Turn   know.Turn
	Recall *regexp.Regexp
	Scouts []string
}

// Recalled says whether the turn made a recall call or started a scout agent: the act gate's test, for the hook notes.
func Recalled(in RecalledIn) bool {
	return domain.Recalled(domain.RecalledIn{Turn: turnOf(in.Turn), Recall: in.Recall, Scouts: in.Scouts})
}

// ActRecallOut is the act gate's default recall pattern and scout types, compiled.
type ActRecallOut = domain.ActRecallOut

// ActRecall is what the act gate counts as a recall when no note tunes it, under the roles r (the agent type is the
// gate_helper role): the hook notes' deny passes on the same.
func ActRecall(r system.Roles) ActRecallOut {
	return domain.ActRecall(domain.ActRecallIn{Config: configOf(r), Ports: portsOf(r)})
}

// MaxActionText is the most bytes the act gate's autorecall text holds: the hook cuts the text to hookon.MaxQuery bytes,
// the same 2000 (this package cannot import hookon, which imports it; a hook test checks the two agree).
const MaxActionText = domain.MaxActionText

// LoosensIn is a call and the notes it may loosen: the on notes are Prefix followed by Segments path segments
// (<hooks>gate/<n>: 1; <hooks>on/<event>/<name>: 2), global/ too.
type LoosensIn struct {
	Tool     string
	Input    json.RawMessage
	Prefix   string
	Segments int
}

// Loosens says whether a call only turns notes off: a kv_write whose every set key is an on note (Prefix and exactly
// Segments segments, global/ too) set to off, whose every deleted key is under Prefix, and that moves no counter (inc,
// dec: a counter is a write of its own). Such a write can only loosen, so nothing refuses it, whatever its patterns say.
func Loosens(in LoosensIn) bool {
	return domain.Loosens(domain.LoosensIn{Tool: in.Tool, Input: in.Input, Prefix: in.Prefix, Segments: in.Segments, GlobalPrefix: store.GlobalPrefix})
}
