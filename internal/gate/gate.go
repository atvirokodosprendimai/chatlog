// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package gate holds the memory-discipline gates: rules that refuse a tool call (PreToolUse) or the end of a turn (Stop)
// when the session skipped a step it owes: the wake, a recall before acting or answering, a scout instead of searching
// by hand. Every gate is off until a note turns it on (hook/gate/<name> = on), and its thresholds and tool patterns are
// notes too (hook/gate/<name>/<param>), so a new rule is a kv_write. Everything here is pure over the notes, the call
// and the turn; the hook package reads them and writes the answer.
package gate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Prefix is where the gates' notes live: hook/gate/<name> turns one on, hook/gate/<name>/<param> tunes it.
const Prefix = "hook/gate/"

// The gates.
const (
	Wake    = "wake"    // PreToolUse: a changing call while the wake is owed and the context is still small
	Act     = "act"     // PreToolUse: the first changing call of a turn before any recall
	Look    = "look"    // PreToolUse: searching the files by hand, call after call, instead of a scout
	LookMCP = "lookmcp" // PreToolUse: the same for chatlog's own lookups
	Recall  = "recall"  // Stop: a question answered with no recall in the turn
)

// Names lists the gates, for messages and the doctor.
var Names = []string{Wake, Act, Look, LookMCP, Recall}

// defaults are each gate's parameters when no note sets them. Tool patterns must match the whole tool name; bash, pass
// and ask patterns are case-insensitive with ^ and $ at each line; agents are comma lists of subagent types.
var defaults = map[string]map[string]string{
	Wake: {
		"below": "15",
		"tool":  `Write|Edit|MultiEdit|NotebookEdit|mcp__.*__mrw_write|mcp__.*__kv_write`,
		"bash":  `\bmrw\b.*\bwrite\b|\bgit\b.*\b(push|commit|merge|rebase|reset|checkout -b)\b|\bscp\b|\brm +-r|>\s*[~/]`,
		"pass":  `\bchatlog\s+wake\b`,
	},
	Act: {
		"tool":   `Write|Edit|MultiEdit|NotebookEdit|Agent|mcp__.*__mrw_write`,
		"bash":   `\bgit\s+(-C\s+\S+\s+)?(commit|push)\b|\bmrw\b[^|;&]*\bwrite\b`,
		"recall": `mcp__chatlog__(kv_search|chat_search|kv_read|chat_get|chat_tail)`,
		"scout":  "scout",
		"agents": "scout,human",
		"skip":   "",
	},
	Look: {
		"tool":  "",
		"bash":  `^\s*(timeout [0-9]+ +)?(grep|rg|find|git grep)\s`,
		"n":     "3",
		"high":  "30",
		"nhigh": "1",
		"pass":  "",
		"scout": "scout",
	},
	LookMCP: {
		"tool":  `mcp__chatlog__(chat_search|chat_get|kv_search)`,
		"bash":  "",
		"n":     "3",
		"high":  "30",
		"nhigh": "1",
		"pass":  "",
		"scout": "scout",
	},
	Recall: {
		"recall": `mcp__chatlog__(kv_search|chat_search|kv_read)`,
		"scout":  "scout",
		"ask":    `\?`,
	},
}

// Params lists each gate's parameters, for the doctor and the instructions.
func Params(name string) []string {
	var out []string
	for k := range defaults[name] {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Gates is what the notes turned on, read. A gate that is off is nil.
type Gates struct {
	Wake   *WakeGate
	Act    *ActGate
	Look   []*LookGate // look and lookmcp: one implementation, two sets of patterns
	Recall *RecallGate
}

// Any says whether a gate is on.
func (g Gates) Any() bool { return g.Wake != nil || g.Act != nil || len(g.Look) > 0 || g.Recall != nil }

// AnyPre says whether a PreToolUse gate is on.
func (g Gates) AnyPre() bool { return g.Wake != nil || g.Act != nil || len(g.Look) > 0 }

// On lists the gates that are on, in Names order.
func (g Gates) On() []string {
	var out []string
	if g.Wake != nil {
		out = append(out, Wake)
	}
	if g.Act != nil {
		out = append(out, Act)
	}
	for _, l := range g.Look {
		out = append(out, l.Name)
	}
	if g.Recall != nil {
		out = append(out, Recall)
	}
	return out
}

// WakeGate refuses a changing call while a wake is owed and the context used is under Below percent: a session that
// loaded its wake list holds far more than that, so one under it has not woken.
type WakeGate struct {
	Below            int
	Tool, Bash, Pass *regexp.Regexp
}

// ActGate refuses the first changing call of a turn until the turn recalled (a recall tool or a scout agent).
type ActGate struct {
	Tool, Bash, Recall, Skip *regexp.Regexp
	Scouts, Agents           []string
}

// LookGate counts a turn's lookups by hand (a Bash command whose first line is a search, or a lookup tool): the Nth gets a
// reminder, every one after it is refused unless a scout ran in the turn. At or over High percent of the context N is NHigh.
type LookGate struct {
	Name           string
	Tool, Bash     *regexp.Regexp
	Pass           *regexp.Regexp
	N, High, NHigh int
	Scouts         []string
}

// RecallGate blocks the end of a turn once when the prompt asked a question and the turn made no recall.
type RecallGate struct {
	Recall, Ask *regexp.Regexp
	Scouts      []string
}

// ParseIn is the notes a hook read (any keys; only hook/gate/ ones are looked at).
type ParseIn struct {
	KVs []store.KV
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
	on := map[string]bool{}
	params := map[string]map[string]string{}
	unknown := map[string]bool{}
	var out ParseOut
	for _, e := range in.KVs {
		rest, ok := strings.CutPrefix(e.Key, Prefix)
		if !ok {
			continue
		}
		name, param, hasParam := strings.Cut(rest, "/")
		if _, known := defaults[name]; !known {
			out.Bad = append(out.Bad, e.Key)
			continue
		}
		if !hasParam {
			on[name] = strings.EqualFold(strings.TrimSpace(e.Value), "on")
			continue
		}
		if _, known := defaults[name][param]; !known {
			out.Bad = append(out.Bad, e.Key)
			unknown[name] = true // a typo of a known parameter: the gate stays off rather than run half-tuned
			continue
		}
		if params[name] == nil {
			params[name] = map[string]string{}
		}
		params[name][param] = e.Value
	}
	for _, name := range Names {
		if !on[name] {
			continue
		}
		p := func(k string) string {
			if v, ok := params[name][k]; ok {
				return strings.TrimSpace(v)
			}
			return defaults[name][k]
		}
		var bad []string
		tool := func(k string) *regexp.Regexp { return compile(k, p(k), toolRX, &bad, name) }
		input := func(k string) *regexp.Regexp { return compile(k, p(k), inRX, &bad, name) }
		num := func(k string) int {
			n, err := strconv.Atoi(p(k))
			if err != nil || n < 0 {
				bad = append(bad, Prefix+name+"/"+k)
			}
			return n
		}
		switch name {
		case Wake:
			g := &WakeGate{Below: num("below"), Tool: tool("tool"), Bash: input("bash"), Pass: input("pass")}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Wake = g
			}
		case Act:
			g := &ActGate{Tool: tool("tool"), Bash: input("bash"), Recall: tool("recall"), Skip: input("skip"),
				Scouts: list(p("scout")), Agents: list(p("agents"))}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Act = g
			}
		case Look, LookMCP:
			g := &LookGate{Name: name, Tool: tool("tool"), Bash: input("bash"), Pass: input("pass"),
				N: num("n"), High: num("high"), NHigh: num("nhigh"), Scouts: list(p("scout"))}
			if g.N < 1 || g.NHigh < 1 {
				bad = append(bad, Prefix+name+"/n")
			}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Look = append(out.Gates.Look, g)
			}
		case Recall:
			g := &RecallGate{Recall: tool("recall"), Ask: input("ask"), Scouts: list(p("scout"))}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Recall = g
			}
		}
		out.Bad = append(out.Bad, bad...)
	}
	return out
}

// compile reads one pattern parameter; "" is a pattern that matches nothing (nil).
func compile(param, v string, rx func(string) (*regexp.Regexp, error), bad *[]string, name string) *regexp.Regexp {
	if v == "" {
		return nil
	}
	r, err := rx(v)
	if err != nil {
		*bad = append(*bad, Prefix+name+"/"+param)
		return nil
	}
	return r
}

// toolRX and inRX are know's two pattern forms: a whole tool name, and an input read line by line, case-insensitive.
func toolRX(s string) (*regexp.Regexp, error) {
	if _, err := regexp.Compile(s); err != nil { // alone first: a value that closes its own group would escape the wrapper
		return nil, err
	}
	return regexp.Compile(`^(?:` + s + `)$`)
}

func inRX(s string) (*regexp.Regexp, error) { return regexp.Compile(`(?im)` + s) }

func list(s string) []string {
	var out []string
	for _, w := range strings.Split(s, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func match(rx *regexp.Regexp, s string) bool { return rx != nil && rx.MatchString(s) }

// CallIn is one tool call, before it runs, and what the hook knows around it.
type CallIn struct {
	Tool     string
	Input    json.RawMessage
	Turn     know.Turn // the actor's turn so far: the prompt and the calls before this one
	HasTurn  bool      // the transcript held the turn; a gate that needs it passes without
	Owed     []string  // the owed wake groups (sit/<g>/armed with no later done)
	UsedPct  int       // percent of the context used; -1 unknown
	Subagent bool      // the call is a subagent's: its lookups never reach the main context
}

// Decision is what PreToolUse answers: Deny refuses the call with that reason; Context is a reminder beside it.
type Decision struct {
	Deny    string
	Context string
}

// PreToolUse runs the PreToolUse gates in order (wake, act, look, lookmcp); the first refusal wins, reminders add up.
func (g Gates) PreToolUse(in CallIn) Decision {
	var d Decision
	var notes []string
	if g.Wake != nil {
		if r := g.Wake.check(in); r != "" {
			return Decision{Deny: r}
		}
	}
	if g.Act != nil {
		if r := g.Act.check(in); r != "" {
			return Decision{Deny: r}
		}
	}
	for _, l := range g.Look {
		deny, note := l.check(in)
		if deny != "" {
			return Decision{Deny: deny}
		}
		if note != "" {
			notes = append(notes, note)
		}
	}
	d.Context = strings.Join(notes, "\n")
	return d
}

// StopIn is a turn that ends.
type StopIn struct {
	Turn           know.Turn
	HasTurn        bool
	StopHookActive bool // Claude Code says a Stop hook already blocked this turn: let it end
}

// Stop answers the Stop gates: a reason to block the end of the turn, or "".
func (g Gates) Stop(in StopIn) string {
	if g.Recall == nil || in.StopHookActive || !in.HasTurn {
		return ""
	}
	if !match(g.Recall.Ask, in.Turn.Prompt) || recalled(in.Turn, g.Recall.Recall, g.Recall.Scouts) {
		return ""
	}
	return "chatlog gate recall: the prompt asks a question and this turn made no recall (kv_search, chat_search, kv_read) and ran no scout agent. Recall first, check the answer against it and the code, then answer again (hook/gate/recall = off turns this gate off)."
}

// bashText is the command of a Bash call, "" for any other tool.
func bashText(tool string, input json.RawMessage) string {
	if tool != "Bash" {
		return ""
	}
	return know.ToolText(tool, input)
}

// subagentType is the type an Agent call starts, "" for any other call.
func subagentType(tool string, input json.RawMessage) string {
	if tool != "Agent" && tool != "Task" {
		return ""
	}
	var a struct {
		Type string `json:"subagent_type"`
	}
	json.Unmarshal(input, &a)
	return a.Type
}

// recalled says whether the turn made a recall call, or started a scout agent.
func recalled(t know.Turn, rx *regexp.Regexp, scouts []string) bool {
	for _, u := range t.Uses {
		if t := subagentType(u.Name, u.Input); match(rx, u.Name) || t != "" && slices.Contains(scouts, t) {
			return true
		}
	}
	return false
}

func (w *WakeGate) check(in CallIn) string {
	if len(in.Owed) == 0 || in.UsedPct < 0 || in.UsedPct >= w.Below {
		return ""
	}
	if !w.changing(in.Tool, in.Input) {
		return ""
	}
	return fmt.Sprintf("chatlog gate wake: WAKE NOT DONE (%s owed, context %d%% < %d%%): run chatlog wake --dump, read every page in ONE turn, then kv_write %s = the LOADED line (or chatlog wake done). Reads are free; this %s call waits for the wake (hook/gate/wake = off turns this gate off).",
		strings.Join(in.Owed, " "), in.UsedPct, w.Below, know.DoneKey(in.Owed[0]), in.Tool)
}

// changing says whether a call changes state, as the wake gate counts it; the wake's own steps never do.
func (w *WakeGate) changing(tool string, input json.RawMessage) bool {
	if tool == "Bash" {
		c := bashText(tool, input)
		return !match(w.Pass, c) && match(w.Bash, c)
	}
	if !match(w.Tool, tool) {
		return false
	}
	if strings.HasSuffix(tool, "__kv_write") && sitOnly(input) {
		return false // writing the done key is how the wake ends
	}
	return true
}

// sitOnly says whether a kv_write sets only situation keys (sit/ or global/sit/) and deletes nothing.
func sitOnly(input json.RawMessage) bool {
	var w struct {
		Set map[string]any `json:"set"`
		Del []string       `json:"del"`
	}
	if json.Unmarshal(input, &w) != nil || len(w.Set) == 0 || len(w.Del) > 0 {
		return false
	}
	for k := range w.Set {
		if !strings.HasPrefix(k, know.SitPrefix) && !strings.HasPrefix(k, store.GlobalPrefix+know.SitPrefix) {
			return false
		}
	}
	return true
}

func (a *ActGate) check(in CallIn) string {
	if !in.HasTurn || match(a.Skip, in.Turn.Prompt) {
		return ""
	}
	if t := subagentType(in.Tool, in.Input); t != "" && slices.Contains(a.Agents, t) {
		return ""
	}
	if !match(a.Tool, in.Tool) && !(in.Tool == "Bash" && match(a.Bash, bashText(in.Tool, in.Input))) {
		return ""
	}
	if recalled(in.Turn, a.Recall, a.Scouts) {
		return ""
	}
	return "chatlog gate act: recall FIRST in this turn: chat_search the user's own words and kv_search the subject (or start a scout agent), then this action (hook/gate/act = off turns this gate off)."
}

// lookup says whether a call is a lookup by hand of this gate's kind.
func (l *LookGate) lookup(tool string, input json.RawMessage) bool {
	if tool == "Bash" {
		first, _, _ := strings.Cut(bashText(tool, input), "\n") // a heredoc body is text, not a search
		return match(l.Bash, first)
	}
	return match(l.Tool, tool)
}

func (l *LookGate) check(in CallIn) (deny, note string) {
	if in.Subagent || !in.HasTurn || !l.lookup(in.Tool, in.Input) {
		return "", ""
	}
	k := 1 // this call's number among the turn's lookups
	for _, u := range in.Turn.Uses {
		if l.lookup(u.Name, u.Input) {
			k++
		}
	}
	n := l.N
	if in.UsedPct >= l.High && l.High > 0 {
		n = l.NHigh
	}
	switch {
	case k < n:
		return "", ""
	case k == n:
		return "", fmt.Sprintf("chatlog gate %s: lookup #%d this turn by hand: the place is unknown, start a scout agent in the background with the question and the intent; the next one is refused", l.Name, k)
	}
	first, _, _ := strings.Cut(bashText(in.Tool, in.Input), "\n")
	if match(l.Pass, first) || recalled(in.Turn, nil, l.Scouts) {
		return "", ""
	}
	return fmt.Sprintf("chatlog gate %s: lookup #%d this turn by hand: start a scout agent (the question and the intent) in the background first (hook/gate/%s = off turns this gate off)", l.Name, k, l.Name), ""
}
