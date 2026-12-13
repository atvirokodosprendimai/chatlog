// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hookon reads the hook notes, <hooks>on/<event>/<name> (docs/hooks.md, "Hook notes"; hooks a role): a note that says what a
// hook does at an event (say a text, refuse a call, move a counter), written with kv_write instead of a script. It is
// pure over the notes, the event and the counts: the hook package reads them, writes the counters and the rows.
// internal/hookon/hookon_words.md says each branch in words.
package hookon

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/shellwords"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// PrefixOf is where the hook notes live under the roles r: <hooks>on/<event>/<name> turns one on,
// <hooks>on/<event>/<name>/<param> tunes it.
func PrefixOf(r system.Roles) string { return r.Prefix("hooks") + "on/" }

// Prefix is PrefixOf the default roles, for callers that do not read the roles yet; they should move to PrefixOf.
var Prefix = PrefixOf(system.Roles{})

// Events maps a Claude Code hook event to the event word of the notes; an event not in it reads no hook note.
var Events = map[string]string{
	"UserPromptSubmit":   "prompt",
	"PreToolUse":         "pretool",
	"PostToolUse":        "posttool",
	"PostToolUseFailure": "posttool",
	"PermissionDenied":   "denied",
	"Stop":               "stop",
	"SubagentStop":       "substop",
}

// Note is one hook note that is on, read.
type Note struct {
	Event, Name   string
	Tool, In, Out *regexp.Regexp // nil: any
	NotIn         *regexp.Regexp // a line of the text it matches skips the note (in's form, in's text); nil: none
	Err           string         // posttool: "yes" (the call failed), "no", or "" (any)
	Key           string         // what the counter is kept by: input, tool, none or similar
	Counter       string         // the counter's name: the note's own unless set
	Count         int64          // the note acts only when its counter is this or more; 0: no threshold
	Window        time.Duration  // a reading note's count is over the last Window by the hook's clock; 0: the whole total
	Action        string         // say, deny, inc, dec, reset, rag or push
	Text          string         // say and deny: the text; inc, dec, reset: the kv key named, "" for the note's own counter; rag: the miss text, "" none; push: the queue prefix
	Rag           []string       // rag: the prefixes its keys are picked under; nil: every shelf
	MinScore      float64        // rag: the least score a key is said with
	Before        bool           // a reading note: its count is read before the event's write (hookon_words.md, "before, when")
	When          string         // a counter name: the note acts only while that counter's session key (key none) is 1 or more
	Intent        *regexp.Regexp // pretool, Bash: the call's description must match (an empty one never does); nil: any
	DenyRag       bool           // a pretool rag: refuse the call when a key passes, naming the keys and their heads
	Command       bool           // match command: in and notin read the Words of a Bash call's command (internal/shellwords/command_words.md)
	LiftNever     bool           // lift never: a pretool deny refuses every call it matches, a recall in the turn or not
	// Answer and NotAnswer are stop's: a line of the turn's last answer must match Answer, and none may match NotAnswer
	// (in's form); nil: any. At stop Tool matches the names of the turn's calls, not one call's (hookon_words.md, "block").
	Answer, NotAnswer *regexp.Regexp
	// Mode is an attention note's at stop: log (the default) records the verdict and lets the stop pass, block refuses a
	// stop whose answer lacks the lines (hookon_words.md, "attention").
	Mode string
}

// ParseIn is the notes a hook read (any keys; only those under PrefixOf(Roles) are looked at) and the roles.
type ParseIn struct {
	KVs   []store.KV
	Roles system.Roles
}

// ParseOut is the notes on, by event and name, and the keys that do not read, to be named at the next prompt.
type ParseOut struct {
	Notes []Note
	Bad   []string
}

// Parse reads the hook notes. A note with a key that does not read stays off and the key is named in Bad.
func Parse(in ParseIn) ParseOut {
	type raw struct {
		on, bad bool
		params  map[string]string
	}
	notes := map[string]*raw{} // by <event>/<name>
	bad := map[string]bool{}
	prefix := PrefixOf(in.Roles)
	for _, e := range in.KVs {
		rest, ok := strings.CutPrefix(e.Key, prefix)
		if !ok {
			continue
		}
		parts := strings.Split(rest, "/")
		if len(parts) < 2 || len(parts) > 3 || !slices.Contains(eventWords, parts[0]) || !nameRX.MatchString(parts[1]) {
			bad[e.Key] = true
			continue
		}
		id := parts[0] + "/" + parts[1]
		r := notes[id]
		if r == nil {
			r = &raw{params: map[string]string{}}
			notes[id] = r
		}
		if len(parts) == 2 {
			switch v := strings.ToLower(strings.TrimSpace(e.Value)); v {
			case "on", "off":
				r.on = v == "on"
			default:
				bad[e.Key], r.bad = true, true // neither on nor off: said, not guessed
			}
			continue
		}
		if !takes(parts[0], parts[2]) {
			bad[e.Key], r.bad = true, true // a parameter this event does not have: the note stays off
			continue
		}
		r.params[parts[2]] = strings.TrimSpace(e.Value)
	}
	var out ParseOut
	for id, r := range notes {
		if !r.on || r.bad {
			continue
		}
		event, name, _ := strings.Cut(id, "/")
		n, nb := read(prefix, event, name, r.params)
		for _, k := range nb {
			bad[k] = true
		}
		if len(nb) == 0 {
			out.Notes = append(out.Notes, n)
		}
	}
	slices.SortFunc(out.Notes, func(a, b Note) int { return strings.Compare(a.Event+"/"+a.Name, b.Event+"/"+b.Name) })
	out.Bad = sorted(bad)
	return out
}

// The event words, in the order a turn meets them.
var eventWords = []string{"prompt", "pretool", "denied", "posttool", "stop", "substop"}

var (
	nameRX    = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)    // a note's and a counter's name
	sessionRX = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`) // a session id that may name a counter key
)

// maxCount is the largest threshold, the largest inc of a counter (docs/kv-counter.md).
const maxCount = 1000000000

func toolEvent(e string) bool { return e == "pretool" || e == "posttool" || e == "denied" }

func moving(action string) bool { return action == "inc" || action == "dec" || action == "reset" }

// takes says whether an event has a parameter.
func takes(event, param string) bool {
	switch param {
	case "tool":
		return toolEvent(event) || event == "stop" // at stop: a tool the turn called
	case "match":
		return toolEvent(event)
	case "answer", "notanswer":
		return event == "stop" // only a turn that ends has its last answer
	case "mode":
		return event == "stop" // only a turn that ends has an answer to check
	case "lift":
		return event == "pretool"
	case "out":
		return event == "posttool" || event == "denied"
	case "err":
		return event == "posttool"
	case "in", "notin", "key", "counter", "count", "window", "action", "minscore", "miss", "before", "when", "intent", "deny":
		return true
	}
	return false
}

// read builds one note that is on from its parameters; bad names the parameter keys (under prefix) whose value does not
// read.
func read(prefix, event, name string, p map[string]string) (Note, []string) {
	n := Note{Event: event, Name: name, Key: "input", Counter: name}
	var bad []string
	key := func(param string) string { return prefix + event + "/" + name + "/" + param }
	rx := func(param string, compile func(string) (*regexp.Regexp, error)) *regexp.Regexp {
		v, ok := p[param]
		if !ok || v == "" {
			return nil // any
		}
		r, err := compile(v)
		if err != nil {
			bad = append(bad, key(param))
		}
		return r
	}
	n.Tool, n.In, n.Out, n.Intent = rx("tool", gate.ToolRX), rx("in", gate.InputRX), rx("out", gate.InputRX), rx("intent", gate.InputRX)
	n.NotIn = rx("notin", gate.InputRX)
	n.Answer, n.NotAnswer = rx("answer", gate.InputRX), rx("notanswer", gate.InputRX)
	if v, ok := p["match"]; ok {
		switch v {
		case "input":
		case "command":
			n.Command = true
		default:
			bad = append(bad, key("match"))
		}
	}
	if _, ok := p["intent"]; ok && event != "pretool" {
		bad = append(bad, key("intent")) // only a call about to run has its description to match
	}
	if v, ok := p["err"]; ok {
		switch v {
		case "yes", "no":
			n.Err = v
		case "any":
		default:
			bad = append(bad, key("err"))
		}
	}
	if v, ok := p["key"]; ok {
		if v == "input" || v == "none" || v == "similar" || v == "tool" && toolEvent(event) {
			n.Key = v
		} else {
			bad = append(bad, key("key"))
		}
	}
	if v, ok := p["counter"]; ok {
		if nameRX.MatchString(v) {
			n.Counter = v
		} else {
			bad = append(bad, key("counter"))
		}
	}
	if v, ok := p["count"]; ok {
		c, err := strconv.ParseInt(v, 10, 64)
		if err != nil || c < 1 || c > maxCount {
			bad = append(bad, key("count"))
		}
		n.Count = c
	}
	if v, ok := p["window"]; ok {
		w, err := time.ParseDuration(v)
		if err != nil || w < minWindow || w > maxWindow {
			bad = append(bad, key("window"))
		}
		n.Window = w
	}
	v, ok := p["action"]
	word, rest := v, ""
	if i := strings.IndexFunc(v, unicode.IsSpace); i >= 0 {
		word, rest = v[:i], strings.TrimSpace(v[i:])
	}
	switch {
	case !ok:
		bad = append(bad, key("action")) // a note with nothing to do is named, not kept doing nothing
	case word == "say" && rest != "", word == "deny" && rest != "" && event == "pretool", word == "block" && rest != "" && event == "stop":
		n.Action, n.Text = word, rest
	case word == "attention" && rest == "" && (event == "prompt" || event == "stop"):
		n.Action = word
		if event == "stop" {
			n.Mode = "log"
		}
	case moving(word) && len(strings.Fields(rest)) <= 1 && (rest == "" || store.CheckKey(rest) == nil):
		n.Action, n.Text = word, rest
		if n.Count > 0 {
			bad = append(bad, key("count")) // the count is read after the one write: a move cannot wait on it
		}
		if n.Window != 0 {
			bad = append(bad, key("window")) // the moves stay plain incs: a window is how a reading note reads them
		}
	case word == "rag" && prefixes(rest):
		n.Action, n.MinScore = word, DefaultMinScore
		if rest != "" {
			n.Rag = strings.Fields(rest) // none: nil, every shelf
		}
	case word == "push" && (event == "posttool" || event == "denied") && pushPrefix(rest):
		n.Action, n.Text = word, strings.TrimSuffix(rest, "/")
	default:
		bad = append(bad, key("action"))
	}
	if v, ok := p["minscore"]; ok { // only a rag reads it: elsewhere it would tune nothing
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || !(f >= 0 && f <= 1) || word != "rag" {
			bad = append(bad, key("minscore"))
		} else {
			n.MinScore = f
		}
	}
	if v, ok := p["miss"]; ok {
		if v == "" || word != "rag" {
			bad = append(bad, key("miss"))
		} else {
			n.Text = v
		}
	}
	if v, ok := p["before"]; ok {
		switch {
		case v != "yes" && v != "no", v == "yes" && (moving(word) || n.Window != 0):
			bad = append(bad, key("before")) // a move is the write itself; a window reads rows, not the sum before
		default:
			n.Before = v == "yes"
		}
	}
	if v, ok := p["when"]; ok {
		if !nameRX.MatchString(v) || moving(word) {
			bad = append(bad, key("when")) // a move cannot wait on a read, as with count
		} else {
			n.When = v
		}
	}
	if v, ok := p["deny"]; ok {
		if v != "yes" && v != "no" || event != "pretool" || word != "rag" {
			bad = append(bad, key("deny")) // only a call about to run can be refused, and only a rag has keys to name
		} else {
			n.DenyRag = v == "yes"
		}
	}
	if v, ok := p["lift"]; ok {
		if v != "recall" && v != "never" || word != "deny" {
			bad = append(bad, key("lift")) // only a deny has a refusal to lift
		} else {
			n.LiftNever = v == "never"
		}
	}
	if v, ok := p["mode"]; ok {
		if v != "log" && v != "block" || word != "attention" {
			bad = append(bad, key("mode")) // only attention has a verdict to log or to block on
		} else {
			n.Mode = v
		}
	}
	if word == "attention" && (n.Count > 0 || n.Window != 0 || n.Before || n.When != "") {
		bad = append(bad, key("action")) // attention reads the session's rows, no counter: a threshold or a gate on one would say nothing
	}
	return n, bad
}

// prefixes says whether a rag's words are kv prefixes: each ends in "/" and, that cut, is a key the kv would take, and
// none is under global/ (the notes are read project over global, and a global key counts under its bare prefix).
func prefixes(words string) bool {
	for _, p := range strings.Fields(words) {
		k, ok := strings.CutSuffix(p, "/")
		if !ok || store.CheckKey(k) != nil || strings.HasPrefix(p, store.GlobalPrefix) {
			return false
		}
	}
	return true
}

// pushPrefix says whether a push's word is one kv prefix its items fit under: one trailing "/" dropped, a key the kv
// would take, and with global/ cut 1 to 3 segments, none empty, so <prefix>/<session8>/<seq> fits the store's depth.
func pushPrefix(words string) bool {
	if len(strings.Fields(words)) != 1 {
		return false
	}
	p := strings.TrimSuffix(words, "/")
	segs := strings.Split(strings.TrimPrefix(p, store.GlobalPrefix), "/")
	return p != store.GlobalProject && store.CheckKey(p) == nil && len(segs) <= store.KVDepth-2 && !slices.Contains(segs, "")
}

func sorted(set map[string]bool) []string {
	var out []string
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// MatchIn is one event: its note word (Events), the call or the prompt, the notes on, and the roles they were read with.
type MatchIn struct {
	Event  string
	Tool   string          // tool events: the tool name
	Input  json.RawMessage // tool events: the tool's input
	Prompt string          // prompt: the prompt; stop, substop: the turn's prompt
	Result string          // posttool: the result text, or the failure's error; denied: the classifier's reason
	Failed bool            // posttool: the call failed (PostToolUseFailure)
	// Description is a Bash call's description (the few words Claude Code sends with it), "" none: an intent note
	// matches it, and at pretool it opens the rag's query.
	Description string
	// Tools are the names of the turn's calls (stop: every main-thread call since the person's last prompt, in order) and
	// Answer the turn's last answer (stop): what a stop note's tool, answer and notanswer read.
	Tools   []string
	Answer  string
	Session string
	Notes   []Note
	Roles   system.Roles
}

// Hit is one note that matched: its key text, the text's hash, the kv key it reads or moves ("" none), and the query a
// rag searches with (the similar text of the error of a failure, else of the matched text, cut to MaxQuery bytes first).
type Hit struct {
	Note    Note
	KeyText string
	Hash    string
	Key     string
	Query   string
	When    string // a note with when: the gate counter key, read after the write ("" none)
}

// MatchOut is what one event's notes ask: the hits by name, the counter moves and resets for the one write, and the
// keys whose counts to read after it: whole (Keys) or over a window (Windows, by key then window).
type MatchOut struct {
	Hits    []Hit
	Moves   map[string]int64
	Resets  []string
	Keys    []string
	Windows []Read
	Before  []string // the keys of the hits with before, read before the write
}

// Match finds the notes that match one event.
func Match(in MatchIn) MatchOut {
	out := MatchOut{Moves: map[string]int64{}}
	text := in.Prompt
	if toolEvent(in.Event) {
		text = know.ToolText(in.Tool, in.Input)
	}
	// a write that only turns hook notes off, and a recall or a scout (the way a deny lets go), is never refused by a
	// note: a note cannot lock the session out of undoing it or of the recall it asks for
	act := gate.ActRecall(in.Roles)
	free := in.Event == "pretool" && (gate.Loosens(gate.LoosensIn{Tool: in.Tool, Input: in.Input, Prefix: PrefixOf(in.Roles), Segments: 2}) ||
		gate.Recalled(gate.RecalledIn{Turn: know.Turn{Uses: []know.Use{{Name: in.Tool, Input: in.Input}}}, Recall: act.Recall, Scouts: act.Scouts}))
	session := sessionRX.MatchString(in.Session)
	reset, keys, windows, before := map[string]bool{}, map[string]bool{}, map[Read]bool{}, map[string]bool{}
	for _, n := range in.Notes {
		if n.Event != in.Event || !n.matches(in, text) || (n.Action == "deny" || n.DenyRag) && free {
			continue
		}
		q := text
		if in.Event == "pretool" && in.Tool == "Bash" && in.Description != "" {
			q = in.Description + " " + text // the call's intent first, then its command
		}
		if in.Failed && Similar(tei.Clip(in.Result, MaxSimilar)) != "" { // a blank error, or one of only numbers: every such failure would share one key
			q = in.Result
		}
		kt := keyText(n, in.Tool, text, q)
		h := Hit{Note: n, KeyText: kt, Hash: hash(kt), Query: Similar(tei.Clip(q, MaxQuery))}
		switch {
		case moving(n.Action) && n.Text != "":
			h.Key = n.Text
		case n.Action == "attention":
			// it reads the session's rows, no counter of its own
		case session:
			h.Key = "counter/hook/" + n.Counter + "/" + in.Session + "/" + h.Hash
		case n.Count > 0 || moving(n.Action) || n.Action == "push":
			continue // it needs its own counter (a push: the session its list is named by) and has none: it passes
		}
		if n.When != "" {
			if !session {
				continue // its gate is the session's counter: with no session it passes
			}
			h.When = "counter/hook/" + n.When + "/" + in.Session + "/" + hash("")
			keys[h.When] = true
		}
		out.Hits = append(out.Hits, h)
		switch {
		case h.Key != "" && n.Window > 0:
			windows[Read{Key: h.Key, Window: n.Window}] = true
		case h.Key != "" && n.Before:
			before[h.Key] = true
		case h.Key != "":
			keys[h.Key] = true
		}
		switch n.Action {
		case "inc":
			out.Moves[h.Key]++
		case "dec":
			out.Moves[h.Key]--
		case "reset":
			reset[h.Key] = true
		}
	}
	for k, d := range out.Moves {
		if d == 0 || reset[k] {
			delete(out.Moves, k) // one write cannot both set and move a key: a reset means start again
		}
	}
	out.Resets, out.Keys, out.Before = sorted(reset), sorted(keys), sorted(before)
	for w := range windows {
		out.Windows = append(out.Windows, w)
	}
	slices.SortFunc(out.Windows, func(a, b Read) int {
		return cmp.Or(strings.Compare(a.Key, b.Key), cmp.Compare(a.Window, b.Window))
	})
	slices.SortFunc(out.Hits, func(a, b Hit) int { return strings.Compare(a.Note.Name, b.Note.Name) })
	return out
}

// matches says whether a note's conditions hold for the event; text is what in is matched against, unless the note
// matches command: then in and notin read the command words of the call's Bash command, and a call with none never
// matches.
func (n Note) matches(in MatchIn, text string) bool {
	switch {
	case n.Event == "stop":
		if n.Tool != nil && !slices.ContainsFunc(in.Tools, n.Tool.MatchString) {
			return false // at stop the tool is one the turn called, any of them
		}
	case n.Tool != nil && !n.Tool.MatchString(in.Tool):
		return false
	}
	if n.Answer != nil && !n.Answer.MatchString(in.Answer) || n.NotAnswer != nil && n.NotAnswer.MatchString(in.Answer) {
		return false
	}
	if n.Command { // the command words are read only for a note that got this far, and only when in or notin reads them
		cmd := know.BashCommand(in.Tool, in.Input)
		if cmd == "" {
			return false
		}
		if n.In != nil || n.NotIn != nil {
			text = shellwords.Words(shellwords.WordsIn{Command: cmd}).Words
		}
	}
	if n.In != nil && !n.In.MatchString(text) || n.NotIn != nil && n.NotIn.MatchString(text) {
		return false
	}
	if n.Err == "yes" && !in.Failed || n.Err == "no" && in.Failed {
		return false
	}
	if n.Intent != nil && (in.Tool != "Bash" || in.Description == "" || !n.Intent.MatchString(in.Description)) {
		return false
	}
	return n.Out == nil || n.Out.MatchString(in.Result)
}

// keyText is what a note's counter is kept by: the matched text with whitespace runs made one space, the tool name,
// nothing (one counter per session), or the similar text of the query (Similar).
func keyText(n Note, tool, text, query string) string {
	switch n.Key {
	case "tool":
		return tool
	case "none":
		return ""
	case "similar":
		return Similar(tei.Clip(query, MaxSimilar)) // the regexes read at most 64 KB of a huge error
	}
	return strings.Join(strings.Fields(text), " ")
}

// hash is the first 16 hex of the sha256 of a key text.
func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}

// ActIn is the hits, the counts read after the write (whole by key, Windowed by key and window) and before it (Before,
// by key, for the notes with before), the turn so far (for a deny), what the hook found for each rag that acts, by
// the note's name, and the roles (the notes' prefix a deny names, the agent type a deny lets go after).
type ActIn struct {
	Hits      []Hit
	Counts    map[string]int64
	Windowed  map[Read]int64
	Turn      know.Turn
	Before    map[string]int64
	HasTurn   bool
	ToolUseID string
	Found     map[string][]Found
	// Solved is, per rag name, the solutions of each key it says (ragsolved_words.md); a rag absent here had its edges
	// not read and says its keys as found, never as open.
	Solved map[string]map[string][]Solution
	Roles  system.Roles
	// StopHookActive is stop's: a Stop hook already blocked this turn (Claude Code's stop_hook_active, or a gate that
	// blocks this event), so no block note acts: a turn is never refused twice in a row.
	StopHookActive bool
	// Transcript reads the session's transcript (nil bytes: none, or it could not be read, and the count starts at 1): each
	// line Act emits ends with its seen count from it (transcript.Seen; docs/hooks.md, "The seen count"). Act calls it at
	// most once, at its first line, so a call whose notes say nothing (a deny that passes, a block after a block) reads no
	// file. A nil port adds no count at all (the hook always gives one).
	Transcript func() []byte
	// Attention is the lines the hook made of the session's rows and the attention notes (attention.Lines); nil: they
	// were not read (the hook logged why), and an attention note says nothing. Answer is stop's: the turn's last answer,
	// which an attention note at stop checks against them.
	Attention *attention.LinesOut
	Answer    string
}

// Fired is one note that acted: one row in chatlog events.
type Fired struct {
	Event, Name, Action, Hash string
	Count                     int64
}

// ActOut is what the hits answer: the say texts joined, the first deny, the notes that acted, and how many keys each
// rag that acted said, by name (its row's found=).
type ActOut struct {
	Context, Deny string
	// Block is the first block by name that acted (stop): the reason the turn's end is refused with, "" none.
	Block string
	Fired []Fired
	Found map[string]int
	// Pushes are the push hits that acted, in name order: the hook queues one item for each (docs/hooks.md, "push PREFIX").
	Pushes []Hit
}

// CountIn is a hit's count: the events of its window when the note has one (windowed, by key and window), else the
// count before the write when the note reads before (before, by key), else the counter's whole total (counts, by key).
func (h Hit) CountIn(counts map[string]int64, windowed map[Read]int64, before map[string]int64) int64 {
	if h.Note.Window > 0 {
		return windowed[Read{Key: h.Key, Window: h.Note.Window}]
	}
	if h.Note.Before {
		return before[h.Key]
	}
	return counts[h.Key]
}

// Acts says whether a hit's count holds: its when gate (if any) is 1 or more after the write, and it has no threshold or
// its count (CountIn) is at the threshold or over.
func (h Hit) Acts(counts map[string]int64, windowed map[Read]int64, before map[string]int64) bool {
	if h.When != "" && counts[h.When] < 1 {
		return false
	}
	return h.Note.Count == 0 || h.CountIn(counts, windowed, before) >= h.Note.Count
}

// Act answers the hits.
func Act(in ActIn) ActOut {
	var out ActOut
	var says []string
	var tr []byte
	read := false
	seen := func(line, marker string) string {
		if in.Transcript == nil {
			return line
		}
		if !read && line != "" {
			tr, read = in.Transcript(), true
		}
		return transcript.Seen(transcript.SeenLineIn{Line: line, Marker: marker, Transcript: tr})
	}
	for _, h := range in.Hits {
		count := h.CountIn(in.Counts, in.Windowed, in.Before)
		if !h.Acts(in.Counts, in.Windowed, in.Before) {
			continue
		}
		text := system.Fill(system.FillIn{Text: h.Note.Text, Vars: map[string]string{"count": strconv.FormatInt(count, 10), "key": tei.Clip(h.KeyText, 200)}}).Text
		action := h.Note.Action
		head := "chatlog " + PrefixOf(in.Roles) + h.Note.Event + "/" + h.Note.Name + ":" // a deny's and a block's marker
		switch action {
		case "say":
			says = append(says, seen(text, sayMarker(h.Note.Text, text)))
		case "deny":
			if out.Deny != "" || !h.Note.LiftNever && passes(in, h) {
				continue
			}
			out.Deny = seen(head+" "+text, head)
		case "block":
			if out.Block != "" || in.StopHookActive {
				continue // once: another block won, or a Stop hook already blocked this turn
			}
			out.Block = seen(head+" "+text, head)
		case "rag":
			found, searched := in.Found[h.Note.Name]
			if !searched {
				continue // no search answered (the hook logged why): neither keys nor the miss, said of a memory never read
			}
			keys := Pick(found, h.Note.Rag, h.Note.MinScore, in.Roles)
			if h.Note.DenyRag && len(keys) > 0 && (out.Deny != "" || passes(in, h)) {
				continue // the session looked (a recall after the last same call), or another deny won: silent
			}
			switch {
			case h.Note.DenyRag && len(keys) > 0:
				out.Deny = seen(head+" a tool for this exists: "+toolList(found, keys)+
					": use it, or read a key named (kv_read) and run the call again", head)
				action = "deny"
			case len(keys) > 0:
				mem := "memory"
				if count != 0 { // a rag with no counter says no count
					mem += " x" + strconv.FormatInt(count, 10)
				}
				solved, read := in.Solved[h.Note.Name]
				if !read {
					says = append(says, seen(mem+": "+strings.Join(keys, " "), ": "+strings.Join(keys, " ")))
					break
				}
				// the solved problems first, each solution its own line; the keys with none after, marked open
				var open []string
				for _, k := range keys {
					if len(solved[k]) == 0 {
						open = append(open, k)
						continue
					}
					for _, s := range solved[k][:min(len(solved[k]), MaxSolved)] {
						says = append(says, seen(SolvedLine(k, s), "SOLVED: "+k+" -> "+s.Key))
					}
				}
				if len(open) > 0 {
					says = append(says, seen(mem+" open: "+strings.Join(open, " "), ": "+strings.Join(open, " ")))
				}
			case h.Note.Text != "":
				says, action = append(says, seen(text, sayMarker(h.Note.Text, text))), "miss"
			}
			if out.Found == nil {
				out.Found = map[string]int{}
			}
			out.Found[h.Note.Name] = len(keys)
		case "attention":
			if in.Attention == nil {
				continue // the rows or the notes were not read: nothing is said of attention never scored
			}
			if h.Note.Event != "stop" {
				says = append(says, in.Attention.Attention+"\n"+in.Attention.Neglected)
				count = int64(len(in.Attention.Top))
				break
			}
			if in.StopHookActive {
				continue // a Stop hook already blocked this turn: the answer is not checked twice
			}
			miss := attention.Check(attention.CheckIn{Answer: in.Answer, Lines: *in.Attention}).Missing
			count = int64(len(miss))
			switch {
			case len(miss) == 0:
			case h.Note.Mode == "block" && out.Block == "":
				out.Block = seen(head+" attention lines missing or wrong: "+strings.Join(miss, ", ")+". Expected:\n"+
					in.Attention.Attention+"\n"+in.Attention.Neglected, head)
				action = "block"
			default:
				action = "attention-miss" // log: the row is the verdict, the stop passes
			}
		case "push":
			out.Pushes = append(out.Pushes, h)
		}
		out.Fired = append(out.Fired, Fired{Event: h.Note.Event, Name: h.Note.Name, Action: action, Hash: h.Hash, Count: count})
	}
	out.Context = strings.Join(says, "\n")
	return out
}

// seenMinMarker is the fewest bytes (spaces trimmed) of fixed text a say marker is taken from: a shorter one ("a ", "no ")
// would match entries that are not this note's.
const seenMinMarker = 8

// sayMarker is a say or miss line's seen marker (transcript.Seen): the first fixed part of the note's text (between its
// {vars}) whose transcript.SeenHead (up to its first ": ") has seenMinMarker bytes or more; when none has, the filled
// line's own head, which holds the vars' values: such a note's count then grows only while they stay the same.
func sayMarker(note, line string) string {
	for s := note; s != ""; {
		part, after, found := strings.Cut(s, "{")
		if m := transcript.SeenHead(part); len(strings.TrimSpace(m)) >= seenMinMarker {
			return m
		}
		if !found {
			break
		}
		_, s, _ = strings.Cut(after, "}")
	}
	return transcript.SeenHead(line)
}

// passes says whether a deny lets the call through: no turn was read (no judgement without it), or a recall tool or a
// scout agent ran after the turn's last call of the same key (any in the turn when it holds none); this call itself,
// when the transcript has it already, is not that last call, and neither is a recall or scout call (a note that matches
// every call would else count the recall as the last call and never pass). The match is the note's own (matches).
func passes(in ActIn, h Hit) bool {
	if !in.HasTurn {
		return true
	}
	r := gate.ActRecall(in.Roles)
	recall := func(uses []know.Use) bool {
		return gate.Recalled(gate.RecalledIn{Turn: know.Turn{Uses: uses}, Recall: r.Recall, Scouts: r.Scouts})
	}
	uses := in.Turn.Uses
	last := -1
	for i, u := range uses {
		if u.ID != "" && u.ID == in.ToolUseID || recall(uses[i:i+1]) {
			continue
		}
		t := know.ToolText(u.Name, u.Input)
		if h.Note.matches(MatchIn{Event: h.Note.Event, Tool: u.Name, Input: u.Input, Description: Description(u.Name, u.Input)}, t) && keyText(h.Note, u.Name, t, t) == h.KeyText {
			last = i
		}
	}
	return recall(uses[last+1:])
}

// Description is a Bash call's description (the few words Claude Code sends with it), "" for another tool, for none, or
// for an input that does not parse (the notes then match the call as one with no description). The hook reads the
// call's with it, and passes reads each earlier call's, so an intent note matches both alike.
func Description(tool string, input json.RawMessage) string {
	var v struct {
		Description string `json:"description"`
	}
	if tool != "Bash" || json.Unmarshal(input, &v) != nil {
		return ""
	}
	return v.Description
}
