// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the memory-discipline gates: which gates the notes turn on, and for one tool call
// or one ending turn whether a gate refuses it, reminds, or asks for a recall. It reads no store, role set, transcript
// or clock: the shell (internal/gate) maps the notes, the roles and the turn into the plain values here, and hands in
// the few pure functions it owns (pattern forms, the text of a call, a clip, the texts) as Ports.
package domain

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// PrefixOf is where the gates' notes live: <hooks>gate/<name> turns one on, <hooks>gate/<name>/<param> tunes it.
func PrefixOf(hooks string) string { return hooks + "gate/" }

// The gates.
const (
	Wake    = "wake"    // PreToolUse: a changing call while the wake is owed and the context is still small
	Act     = "act"     // PreToolUse: the first changing call of a turn before any recall
	Look    = "look"    // PreToolUse: searching the files by hand, call after call, instead of a helper agent
	LookMCP = "lookmcp" // PreToolUse: the same for chatlog's own lookups
	Recall  = "recall"  // Stop: a question answered with no recall in the turn
)

// Names lists the gates, for messages and the doctor.
var Names = []string{Wake, Act, Look, LookMCP, Recall}

// defaults are each gate's parameters when no note sets them. Tool patterns must match the whole tool name; bash, pass
// and ask patterns are case-insensitive with ^ and $ at each line; agents are comma lists of subagent types. scout and
// agents default to the roles gate_helper and gate_helpers (roleDefault), "" here.
var defaults = map[string]map[string]string{
	Wake: {
		"below": "15",
		"tool":  `Write|Edit|MultiEdit|NotebookEdit|mcp__.*__kv_write`,
		"bash":  `\bgit\b.*\b(push|commit|merge|rebase|reset|checkout -b)\b|\bscp\b|\brm +-r|(^|[^0-9&>])>>?\s*(~|/[^d\s])`,
		"pass":  `\bchatlog\s+wake\b[^;&|\n]*`,
	},
	Act: {
		"tool":       `Write|Edit|MultiEdit|NotebookEdit|Agent|Task`,
		"bash":       `\bgit\s+(-C\s+\S+\s+)?(commit|push)\b`,
		"recall":     `mcp__chatlog__(kv_search|chat_search|kv_read|chat_get|chat_tail)`,
		"scout":      "",
		"agents":     "",
		"skip":       "",
		"autorecall": "on",
	},
	Look: {
		"tool":  "",
		"bash":  `^\s*(timeout [0-9]+ +)?(grep|rg|find|git grep)\s`,
		"n":     "3",
		"high":  "30",
		"nhigh": "1",
		"pass":  "",
		"scout": "",
	},
	LookMCP: {
		"tool":  `mcp__chatlog__(chat_search|chat_get|kv_search)`,
		"bash":  "",
		"n":     "3",
		"high":  "30",
		"nhigh": "1",
		"pass":  "",
		"scout": "",
	},
	Recall: {
		"recall": `mcp__chatlog__(kv_search|chat_search|kv_read)`,
		"scout":  "",
		"ask":    `\?`,
	},
}

// Config is what the gates take from the roles and the store, as plain values: the hooks prefix, the agent type that
// counts as a helper (Helper) and the types that pass the act gate (Helpers), the extra tool and bash patterns, the
// situations prefix, and the store's global prefix.
type Config struct {
	Hooks, Helper, ToolExtra, BashExtra, Situations, GlobalPrefix string
	Helpers                                                       []string
}

// Ports are the pure functions the shell owns and hands in: ToolRX and InputRX are the two pattern forms of the notes,
// Text the text a signature is matched against (the command for Bash), Clip a string within n bytes on a rune
// boundary, Say a gate text with its vars filled.
type Ports struct {
	ToolRX, InputRX func(string) (*regexp.Regexp, error)
	Text            func(tool string, input json.RawMessage) string
	Clip            func(s string, n int) string
	Say             func(name string, vars map[string]string) string
}

// env is what every gate reads besides its own parameters.
type env struct {
	c Config
	p Ports
}

// roleDefault is a parameter's default: the roles' agent types for scout and agents; for the wake and act gates' tool
// and bash, the table's pattern with the extra pattern added as one more alternative when there is one; else the table's.
func roleDefault(c Config, name, param string) string {
	switch param {
	case "scout":
		return c.Helper
	case "agents":
		return strings.Join(c.Helpers, ",")
	case "tool", "bash":
		extra := c.ToolExtra
		if param == "bash" {
			extra = c.BashExtra
		}
		if extra != "" && (name == Wake || name == Act) {
			return defaults[name][param] + "|" + extra
		}
	}
	return defaults[name][param]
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
	e      env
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
	e                env
}

// ActGate refuses the first changing call of a turn until the turn recalled (a recall tool or a scout agent); with
// AutoRecall it does not refuse: the first such call passes with the text to search (Decision.Recall), and the turn's
// later ones pass.
type ActGate struct {
	Tool, Bash, Recall, Skip *regexp.Regexp
	Scouts, Agents           []string
	AutoRecall               bool
	e                        env
}

// LookGate counts a turn's lookups by hand (a Bash command whose first line is a search, or a lookup tool): the Nth gets a
// reminder, every one after it is refused unless a scout ran in the turn. At or over High percent of the context N is NHigh.
type LookGate struct {
	Name           string
	Tool, Bash     *regexp.Regexp
	Pass           *regexp.Regexp
	N, High, NHigh int
	Scouts         []string
	e              env
}

// RecallGate blocks the end of a turn once when the prompt asked a question and the turn made no recall.
type RecallGate struct {
	Recall, Ask *regexp.Regexp
	Scouts      []string
	e           env
}

// KV is one note: a key and its value.
type KV struct {
	Key, Value string
}

// ParseIn is the notes a hook read (any keys; only the gates' ones, under PrefixOf(Config.Hooks), are looked at), the
// config and the ports.
type ParseIn struct {
	KVs    []KV
	Config Config
	Ports  Ports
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
	prefix := PrefixOf(in.Config.Hooks)
	e := env{c: in.Config, p: in.Ports}
	out := ParseOut{Gates: Gates{e: e}}
	for _, kv := range in.KVs {
		rest, ok := strings.CutPrefix(kv.Key, prefix)
		if !ok {
			continue
		}
		name, param, hasParam := strings.Cut(rest, "/")
		if _, known := defaults[name]; !known {
			out.Bad = append(out.Bad, kv.Key)
			continue
		}
		if !hasParam {
			switch v := strings.ToLower(strings.TrimSpace(kv.Value)); v {
			case "on", "off":
				on[name] = v == "on"
			default:
				out.Bad = append(out.Bad, kv.Key) // neither on nor off: said, not guessed
			}
			continue
		}
		if _, known := defaults[name][param]; !known {
			out.Bad = append(out.Bad, kv.Key)
			unknown[name] = true // a typo of a known parameter: the gate stays off rather than run half-tuned
			continue
		}
		if params[name] == nil {
			params[name] = map[string]string{}
		}
		params[name][param] = kv.Value
	}
	for _, name := range Names {
		if !on[name] {
			continue
		}
		p := func(k string) string {
			if v, ok := params[name][k]; ok {
				return strings.TrimSpace(v)
			}
			return roleDefault(in.Config, name, k)
		}
		var bad []string
		tool := func(k string) *regexp.Regexp { return compile(prefix, k, p(k), in.Ports.ToolRX, &bad, name) }
		input := func(k string) *regexp.Regexp { return compile(prefix, k, p(k), in.Ports.InputRX, &bad, name) }
		num := func(k string) int {
			n, err := strconv.Atoi(p(k))
			if err != nil || n < 0 || (k == "below" || k == "high") && n > 100 { // a percent: over 100 would gate a full context too
				bad = append(bad, prefix+name+"/"+k)
			}
			return n
		}
		switch name {
		case Wake:
			g := &WakeGate{Below: num("below"), Tool: tool("tool"), Bash: input("bash"), Pass: input("pass"), e: e}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Wake = g
			}
		case Act:
			g := &ActGate{Tool: tool("tool"), Bash: input("bash"), Recall: tool("recall"), Skip: input("skip"),
				Scouts: list(p("scout")), Agents: list(p("agents")), e: e}
			switch v := strings.ToLower(p("autorecall")); v {
			case "on", "off":
				g.AutoRecall = v == "on"
			default:
				bad = append(bad, prefix+name+"/autorecall") // neither on nor off: said, not guessed
			}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Act = g
			}
		case Look, LookMCP:
			g := &LookGate{Name: name, Tool: tool("tool"), Bash: input("bash"), Pass: input("pass"),
				N: num("n"), High: num("high"), NHigh: num("nhigh"), Scouts: list(p("scout")), e: e}
			for k, v := range map[string]int{"n": g.N, "nhigh": g.NHigh} {
				if v < 1 && !slices.Contains(bad, prefix+name+"/"+k) {
					bad = append(bad, prefix+name+"/"+k) // 0 would refuse every lookup
				}
			}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Look = append(out.Gates.Look, g)
			}
		case Recall:
			g := &RecallGate{Recall: tool("recall"), Ask: input("ask"), Scouts: list(p("scout")), e: e}
			if len(bad) == 0 && !unknown[name] {
				out.Gates.Recall = g
			}
		}
		out.Bad = append(out.Bad, bad...)
	}
	return out
}

// compile reads one pattern parameter; "" is a pattern that matches nothing (nil). A bad one is named under prefix.
func compile(prefix, param, v string, rx func(string) (*regexp.Regexp, error), bad *[]string, name string) *regexp.Regexp {
	if v == "" {
		return nil
	}
	r, err := rx(v)
	if err != nil {
		*bad = append(*bad, prefix+name+"/"+param)
		return nil
	}
	return r
}

// texts fills a gate's text with the vars every gate text accepts: the gate's on note (off_key) and its agent types.
func (e env) texts(text, name string, scouts []string, vars map[string]string) string {
	vars["off_key"] = PrefixOf(e.c.Hooks) + name
	vars["scouts"] = strings.Join(scouts, " or ")
	return e.p.Say(text, vars)
}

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

// Use is one tool call of a turn.
type Use struct {
	Name  string
	Input json.RawMessage
	ID    string // the tool_use id
}

// Turn is the actor's turn so far: the prompt the user typed and the tool calls the assistant made after it, in order.
type Turn struct {
	Prompt string
	Uses   []Use
}

// CallIn is one tool call, before it runs, and what the hook knows around it.
type CallIn struct {
	Tool      string
	Input     json.RawMessage
	Turn      Turn     // the actor's turn so far: the prompt and the calls before this one
	HasTurn   bool     // the transcript held the turn; a gate that needs it passes without
	Owed      []string // the owed wake groups (<situations><g>/armed with no later done)
	Session   string   // the session segment of the owed wakes' done keys (<g>/done/<S>); "" the legacy <g>/done
	UsedPct   int      // percent of the context used; -1 unknown
	Subagent  bool     // the call is a subagent's: its lookups never reach the main context
	ToolUseID string   // the call's id: the transcript may hold the call already, and it is not counted twice
	// Seen marks a text the gates emit with its seen count; nil: the text as it is.
	Seen func(string) string
}

// seen is a gate's text marked by the caller's Seen port; nil port or no text: as it is.
func seen(port func(string) string, s string) string {
	if port == nil || s == "" {
		return s
	}
	return port(s)
}

// Decision is what PreToolUse answers: Deny refuses the call with that reason; Context is a reminder beside it. Recall
// is the act gate's autorecall: the text the hook searches memory with before the call passes ("" for none).
type Decision struct {
	Deny    string
	Context string
	Recall  string
}

// Needs says what a call's PreToolUse gates must read: the turn, the context used, the owed wakes. A call that no gate
// looks at needs none of them, so its hook reads the notes and nothing more.
func (g Gates) Needs(tool string, input json.RawMessage, subagent bool) (turn, pct, owed bool) {
	if g.Wake != nil && !subagent && g.Wake.changing(tool, input) {
		pct, owed = true, true
	}
	if g.Act != nil && g.Act.acting(tool, input) {
		turn = true
	}
	for _, l := range g.Look {
		if !subagent && l.lookup(tool, input) {
			turn, pct = true, true
		}
	}
	return turn, pct, owed
}

// PreToolUse runs the PreToolUse gates in order (wake, act, look, lookmcp); the first refusal wins, reminders add up.
func (g Gates) PreToolUse(in CallIn) Decision {
	if g.loosens(in.Tool, in.Input) {
		return Decision{} // turning a gate off is never refused: else a note could lock the session out of its own tools
	}
	var d Decision
	var notes []string
	if g.Wake != nil {
		if r := g.Wake.check(in); r != "" {
			return Decision{Deny: seen(in.Seen, r)}
		}
	}
	var free *regexp.Regexp // act's recall: the turn's first recall, when it is a lookup, is not counted by look or lookmcp
	if g.Act != nil {
		r, q := g.Act.check(in)
		if r != "" {
			return Decision{Deny: seen(in.Seen, r)}
		}
		d.Recall = q
		if !match(g.Act.Skip, in.Turn.Prompt) { // a skipped prompt: act needs no recall, so none is free
			free = g.Act.Recall
		}
	}
	for _, l := range g.Look {
		deny, note := l.check(in, free)
		if deny != "" {
			return Decision{Deny: seen(in.Seen, deny)}
		}
		if note != "" {
			notes = append(notes, seen(in.Seen, note))
		}
	}
	d.Context = strings.Join(notes, "\n")
	return d
}

// StopIn is a turn that ends.
type StopIn struct {
	Turn           Turn
	HasTurn        bool
	StopHookActive bool                // Claude Code says a Stop hook already blocked this turn: let it end
	Seen           func(string) string // as CallIn's: marks the refusal with its seen count; nil: as it is
}

// Stop answers the Stop gates: a reason to block the end of the turn, or "".
func (g Gates) Stop(in StopIn) string {
	if g.Recall == nil || in.StopHookActive || !in.HasTurn {
		return ""
	}
	if !match(g.Recall.Ask, in.Turn.Prompt) || recalled(in.Turn, g.Recall.Recall, g.Recall.Scouts) {
		return ""
	}
	return seen(in.Seen, g.Recall.e.texts("gate-recall", Recall, g.Recall.Scouts, map[string]string{}))
}

// bashText is the command of a Bash call, "" for any other tool.
func (e env) bashText(tool string, input json.RawMessage) string {
	if tool != "Bash" {
		return ""
	}
	return e.p.Text(tool, input)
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
func recalled(t Turn, rx *regexp.Regexp, scouts []string) bool {
	for _, u := range t.Uses {
		if st := subagentType(u.Name, u.Input); match(rx, u.Name) || st != "" && slices.Contains(scouts, st) {
			return true
		}
	}
	return false
}

// RecalledIn is a turn (or a part of one) and what counts as a recall in it: a tool whose whole name Recall matches, or
// an agent of a type in Scouts.
type RecalledIn struct {
	Turn   Turn
	Recall *regexp.Regexp
	Scouts []string
}

// Recalled says whether the turn made a recall call or started a scout agent: the act gate's test, for the hook notes.
func Recalled(in RecalledIn) bool { return recalled(in.Turn, in.Recall, in.Scouts) }

// ActRecallIn is the config and the ports the default recall pattern is compiled with.
type ActRecallIn struct {
	Config Config
	Ports  Ports
}

// ActRecallOut is the act gate's default recall pattern and scout types, compiled.
type ActRecallOut struct {
	Recall *regexp.Regexp
	Scouts []string
}

// ActRecall is what the act gate counts as a recall when no note tunes it, under the config (the agent type is the
// Helper): the hook notes' deny passes on the same.
func ActRecall(in ActRecallIn) ActRecallOut {
	rx, _ := in.Ports.ToolRX(defaults[Act]["recall"]) // a constant that compiles (the act gate's tests use it)
	return ActRecallOut{Recall: rx, Scouts: list(roleDefault(in.Config, Act, "scout"))}
}

// check refuses a changing call while a wake is owed and the context is small. A subagent's call is not the wake's: the
// wake is the main session's load, and a subagent has its own context.
func (w *WakeGate) check(in CallIn) string {
	if in.Subagent || len(in.Owed) == 0 || in.UsedPct < 0 || in.UsedPct >= w.Below {
		return ""
	}
	if !w.changing(in.Tool, in.Input) {
		return ""
	}
	done := w.e.c.Situations + in.Owed[0] + "/done"
	if in.Session != "" {
		done += "/" + in.Session
	}
	return w.e.texts("gate-wake", Wake, nil, map[string]string{"owed": strings.Join(in.Owed, " "), "pct": strconv.Itoa(in.UsedPct),
		"below": strconv.Itoa(w.Below), "done_key": done, "tool": in.Tool})
}

// changing says whether a call changes state, as the wake gate counts it. The wake's own steps never do: what the pass
// pattern matches is taken out of the command first, so a change chained after a wake step is still a change.
func (w *WakeGate) changing(tool string, input json.RawMessage) bool {
	if tool == "Bash" {
		c := w.e.bashText(tool, input)
		if w.Pass != nil {
			c = w.Pass.ReplaceAllString(c, "")
		}
		return match(w.Bash, c)
	}
	if !match(w.Tool, tool) {
		return false
	}
	if strings.HasSuffix(tool, "__kv_write") && sitOnly(input, w.e.c.Situations, w.e.c.GlobalPrefix) {
		return false // writing the done key is how the wake ends
	}
	return true
}

// sitOnly says whether a kv_write sets only situation keys (under sit, the situations role, or its global/ form) and
// deletes nothing.
func sitOnly(input json.RawMessage, sit, global string) bool {
	var w struct {
		Set map[string]any `json:"set"`
		Del []string       `json:"del"`
	}
	if sit == "" || json.Unmarshal(input, &w) != nil || len(w.Set) == 0 || len(w.Del) > 0 {
		return false
	}
	for k := range w.Set {
		if !strings.HasPrefix(k, sit) && !strings.HasPrefix(k, global+sit) {
			return false
		}
	}
	return true
}

// acting says whether a call is one the act gate judges: a changing tool or command, and not an agent of a passing type.
func (a *ActGate) acting(tool string, input json.RawMessage) bool {
	if t := subagentType(tool, input); t != "" && slices.Contains(a.Agents, t) {
		return false
	}
	return match(a.Tool, tool) || tool == "Bash" && match(a.Bash, a.e.bashText(tool, input))
}

// check answers act for one call: a refusal, or with AutoRecall the text to search.
func (a *ActGate) check(in CallIn) (deny, recall string) {
	if !in.HasTurn || match(a.Skip, in.Turn.Prompt) || !a.acting(in.Tool, in.Input) {
		return "", ""
	}
	if recalled(in.Turn, a.Recall, a.Scouts) {
		return "", ""
	}
	if st := subagentType(in.Tool, in.Input); st != "" && slices.Contains(a.Scouts, st) {
		return "", "" // the call starts the scout: it is the recall
	}
	if !a.AutoRecall {
		return a.e.texts("gate-act", Act, a.Scouts, map[string]string{}), ""
	}
	if in.ToolUseID == "" {
		return "", a.e.actionText(in.Tool, in.Input) // no id: where this call stands in its turn is unknown, so no mark
	}
	for _, u := range in.Turn.Uses {
		if u.ID == in.ToolUseID {
			break // the uses from this call on are not earlier: of parallel calls only those before it count
		}
		if a.acting(u.Name, u.Input) {
			return "", "" // an earlier acting call of this turn passed through here: its search ran already
		}
	}
	return "", a.e.actionText(in.Tool, in.Input)
}

// MaxActionText is the most bytes actionText returns: the hook cuts the text to hookon.MaxQuery bytes, the same 2000
// (the hook package cannot be imported here; a hook test checks the two agree).
const MaxActionText = 2000

// actionText is what the act gate's autorecall searches with: an agent's description and prompt, a command, else the
// paths and the contents of a write; the input's JSON when none of those is there. At most MaxActionText bytes: each
// part is cut to what is left, on a rune boundary, and none is added once nothing is left.

func (e env) actionText(tool string, input json.RawMessage) string {
	var parts []string
	size := 0
	add := func(s ...string) {
		for _, v := range s {
			if v == "" || size >= MaxActionText {
				continue
			}
			sep := 0
			if len(parts) > 0 {
				sep = 1 // the newline before this part
			}
			v = e.p.Clip(v, MaxActionText-size-sep)
			if v == "" {
				continue
			}
			parts = append(parts, v)
			size += len(v) + sep
		}
	}
	switch tool {
	case "Bash":
		add(e.bashText(tool, input))
	case "Agent", "Task":
		var a struct {
			Description string `json:"description"`
			Prompt      string `json:"prompt"`
		}
		if json.Unmarshal(input, &a) == nil {
			add(a.Description, a.Prompt)
		}
	default:
		var w struct {
			FilePath     string `json:"file_path"`
			NotebookPath string `json:"notebook_path"`
			Path         string `json:"path"`
			Content      string `json:"content"`
			NewString    string `json:"new_string"`
			NewSource    string `json:"new_source"`
			Plan         string `json:"plan"`
			Edits        []struct {
				NewString string `json:"new_string"`
			} `json:"edits"`
		}
		if json.Unmarshal(input, &w) == nil {
			add(w.FilePath, w.NotebookPath, w.Path, w.Content, w.NewString, w.NewSource, w.Plan)
			for _, ed := range w.Edits {
				if size >= MaxActionText {
					break
				}
				add(ed.NewString)
			}
		}
	}
	if len(parts) == 0 {
		parts = append(parts, e.p.Clip(e.p.Text(tool, input), MaxActionText))
	}
	if parts[0] == "" {
		return tool // never "": "" is no recall to make, and an acting call with no recall must not pass in silence
	}
	return strings.Join(parts, "\n")
}

// lookup says whether a call is a lookup by hand of this gate's kind.
func (l *LookGate) lookup(tool string, input json.RawMessage) bool {
	if tool == "Bash" {
		first, _, _ := strings.Cut(l.e.bashText(tool, input), "\n") // a heredoc body is text, not a search
		return match(l.Bash, first)
	}
	return match(l.Tool, tool)
}

// check counts this call among the turn's lookups. free (act's recall pattern when act is on and the prompt not skipped,
// else nil) picks the turn's first recall: when that call is a lookup it is the recall act asked for, never counted,
// reminded or refused.
func (l *LookGate) check(in CallIn, free *regexp.Regexp) (deny, note string) {
	if in.Subagent || !in.HasTurn || !l.lookup(in.Tool, in.Input) {
		return "", ""
	}
	var calls []Use // the turn's calls in order, this one last (once, when the transcript has it already)
	for _, u := range in.Turn.Uses {
		if u.ID == "" || u.ID != in.ToolUseID {
			calls = append(calls, u)
		}
	}
	calls = append(calls, Use{Name: in.Tool, Input: in.Input, ID: in.ToolUseID})
	freeAt := -1 // the turn's first recall
	for i, u := range calls {
		if match(free, u.Name) {
			freeAt = i
			break
		}
	}
	if freeAt == len(calls)-1 {
		return "", ""
	}
	k := 0 // this call's number among the turn's lookups, the free one left out
	for i, u := range calls {
		if i != freeAt && l.lookup(u.Name, u.Input) {
			k++
		}
	}
	n := l.N
	if in.UsedPct >= l.High && l.High > 0 {
		n = l.NHigh
	}
	look := func(text string) string {
		return l.e.texts(text, l.Name, l.Scouts, map[string]string{"gate": l.Name, "n": strconv.Itoa(k), "scout_key": PrefixOf(l.e.c.Hooks) + l.Name + "/scout"})
	}
	switch {
	case k < n:
		return "", ""
	case k == n:
		return "", look("gate-look-note")
	}
	first, _, _ := strings.Cut(l.e.bashText(in.Tool, in.Input), "\n")
	if match(l.Pass, first) || recalled(in.Turn, nil, l.Scouts) {
		return "", ""
	}
	return look("gate-look-deny"), ""
}

// LoosensIn is a call and the notes it may loosen: the on notes are Prefix followed by Segments path segments
// (<hooks>gate/<n>: 1; <hooks>on/<event>/<name>: 2), GlobalPrefix too.
type LoosensIn struct {
	Tool         string
	Input        json.RawMessage
	Prefix       string
	Segments     int
	GlobalPrefix string
}

// loosens says whether a call only turns gates off (the gates' notes under the config).
func (g Gates) loosens(tool string, input json.RawMessage) bool {
	return Loosens(LoosensIn{Tool: tool, Input: input, Prefix: PrefixOf(g.e.c.Hooks), Segments: 1, GlobalPrefix: g.e.c.GlobalPrefix})
}

// Loosens says whether a call only turns notes off: a kv_write whose every set key is an on note (Prefix and exactly
// Segments segments, global/ too) set to off, whose every deleted key is under Prefix, and that moves no counter (inc,
// dec: a counter is a write of its own). Such a write can only loosen, so nothing refuses it, whatever its patterns say.
func Loosens(in LoosensIn) bool {
	if !strings.HasSuffix(in.Tool, "__kv_write") {
		return false
	}
	var w struct {
		Set map[string]any `json:"set"`
		Del []string       `json:"del"`
		Inc map[string]any `json:"inc"` // null and {} move nothing
		Dec map[string]any `json:"dec"`
	}
	if json.Unmarshal(in.Input, &w) != nil || len(w.Set)+len(w.Del) == 0 || len(w.Inc)+len(w.Dec) > 0 {
		return false
	}
	noteKey := func(k string) (string, bool) {
		return strings.CutPrefix(strings.TrimPrefix(k, in.GlobalPrefix), in.Prefix)
	}
	for k, v := range w.Set {
		name, ok := noteKey(k)
		if s, isStr := v.(string); !ok || strings.Count(name, "/") != in.Segments-1 || !isStr || !strings.EqualFold(strings.TrimSpace(s), "off") {
			return false
		}
	}
	for _, k := range w.Del {
		if _, ok := noteKey(k); !ok {
			return false
		}
	}
	return true
}
