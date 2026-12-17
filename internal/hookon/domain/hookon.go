// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the hook notes (internal/hookon): reading a note from its kv keys (Parse), the
// notes an event matches (Match), what the hits say, refuse and count (Act), the first-use help (Plan, Decide, Say), the
// windowed count and the rag's picks. Every outside value comes in as a field of an In struct: the shell (internal/hookon)
// reads the kv, the roles, the call's input, the transcript and the sibling packages, and maps them in translate.go.
package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// NotesDir is where, under the roles' "hooks" prefix, the hook notes live: <hooks>on/<event>/<name>.
const NotesDir = "on/"

// Note is one hook note that is on, read.
type Note struct {
	Event, Name   string
	Tool, In, Out *regexp.Regexp // nil: any
	NotIn         *regexp.Regexp // a line of the text it matches skips the note (in's form, in's text); nil: none
	Err           string         // posttool: "yes" (the call failed), "no", or "" (any)
	Key           string         // what the counter is kept by: input, tool, none or similar
	Counter       string         // the counter's name: the note's own unless set
	Count         int64          // the note acts only when its counter is this or more; 0: no threshold
	Max           int64          // the note acts only when its count is this or less; 0: no upper bound
	Window        time.Duration  // a reading note's count is over the last Window by the hook's clock; 0: the whole total
	Action        string         // say, deny, block, inc, dec, reset, rag, push, pop, attention or kind
	Text          string         // say and deny: the text; inc, dec, reset: the kv key named, "" for the note's own counter; rag: the miss text, "" none; push: the queue prefix; pop: the plan's prefix, {agent} in it filled at the event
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
	// Mode is an attention or kind note's at stop: log (the default) records the verdict and lets the stop pass, block
	// refuses a stop that fails the check (hookon_words.md, "attention" and "kind").
	Mode string
	// Actor says which calls the note acts on: "" or any: every call; main: only the main thread's (no agent id); sub:
	// only a subagent's.
	Actor string
	// Entry says which sessions the note acts in, by the session's CLAUDE_CODE_ENTRYPOINT: "" or any: every session;
	// cli: only an interactive one (entrypoint cli...); sdk: only claude -p or an SDK run (entrypoint sdk...). An empty or
	// other entrypoint is unknown: cli and sdk notes do not act on it (entry.go).
	Entry string
}

// KV is one kv note as Parse reads it: its key and its value.
type KV struct {
	Key, Value string
}

// Syntax is what Parse asks of the shell, all pure functions and constants of the kv: how a tool pattern and an input
// pattern compile, whether a key is one the kv takes, the prefix of a global key, the global project's name and the
// deepest key.
type Syntax struct {
	ToolRX, InputRX func(string) (*regexp.Regexp, error)
	CheckKey        func(string) error
	GlobalPrefix    string
	GlobalProject   string
	KVDepth         int
}

// ParseIn is the notes a hook read (any keys; only those under Prefix, the notes' prefix, are looked at).
type ParseIn struct {
	Prefix string
	KVs    []KV
	Syntax Syntax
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
	prefix := in.Prefix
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
		n, nb := read(prefix, event, name, r.params, in.Syntax)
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

// PopAgent is the word a pop's prefix may hold for the agent's name; the hook fills it from the event (docs/hooks.md,
// "pop PREFIX").
const PopAgent = "{agent}"

// ToolEvent says whether an event word is one of a call: its text is the call's, not a prompt.
func ToolEvent(e string) bool { return e == "pretool" || e == "posttool" || e == "denied" }

func moving(action string) bool { return action == "inc" || action == "dec" || action == "reset" }

// takes says whether an event has a parameter.
func takes(event, param string) bool {
	switch param {
	case "tool":
		return ToolEvent(event) || event == "stop" // at stop: a tool the turn called
	case "match":
		return ToolEvent(event)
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
	case "in", "notin", "key", "counter", "count", "max", "window", "action", "minscore", "miss", "before", "when", "intent", "deny", "actor", "entry":
		return true
	}
	return false
}

// read builds one note that is on from its parameters; bad names the parameter keys (under prefix) whose value does not
// read.
func read(prefix, event, name string, p map[string]string, syn Syntax) (Note, []string) {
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
	n.Tool, n.In, n.Out, n.Intent = rx("tool", syn.ToolRX), rx("in", syn.InputRX), rx("out", syn.InputRX), rx("intent", syn.InputRX)
	n.NotIn = rx("notin", syn.InputRX)
	n.Answer, n.NotAnswer = rx("answer", syn.InputRX), rx("notanswer", syn.InputRX)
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
		if v == "input" || v == "none" || v == "similar" || v == "tool" && ToolEvent(event) {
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
	if v, ok := p["max"]; ok {
		c, err := strconv.ParseInt(v, 10, 64)
		if err != nil || c < 1 || c > maxCount {
			bad = append(bad, key("max"))
		}
		n.Max = c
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
	case word == "kind" && rest == "" && event == "stop":
		n.Action, n.Mode = word, "log"
	case moving(word) && len(strings.Fields(rest)) <= 1 && (rest == "" || syn.CheckKey(rest) == nil):
		n.Action, n.Text = word, rest
		if n.Count > 0 {
			bad = append(bad, key("count")) // the count is read after the one write: a move cannot wait on it
		}
		if n.Max > 0 {
			bad = append(bad, key("max")) // as with count: a move is the write the count is read after
		}
		if n.Window != 0 {
			bad = append(bad, key("window")) // the moves stay plain incs: a window is how a reading note reads them
		}
	case word == "rag" && prefixes(rest, syn):
		n.Action, n.MinScore = word, DefaultMinScore
		if rest != "" {
			n.Rag = strings.Fields(rest) // none: nil, every shelf
		}
	case word == "push" && (event == "posttool" || event == "denied") && pushPrefix(rest, syn):
		n.Action, n.Text = word, strings.TrimSuffix(rest, "/")
	case word == "pop" && event == "stop" && pushPrefix(strings.ReplaceAll(rest, PopAgent, "agent"), syn):
		n.Action, n.Text = word, strings.TrimSuffix(rest, "/") // its urgent list <prefix>/now must fit the store's depth too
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
		if v != "log" && v != "block" || word != "attention" && word != "kind" {
			bad = append(bad, key("mode")) // only attention and kind have a verdict to log or to block on
		} else {
			n.Mode = v
		}
	}
	if v, ok := p["actor"]; ok {
		if a := ParseActor(ParseActorIn{Word: v}); a.OK {
			n.Actor = a.Actor
		} else {
			bad = append(bad, key("actor")) // any, main or sub: other words are said, not guessed
		}
	}
	if v, ok := p["entry"]; ok {
		if e := ParseEntry(ParseEntryIn{Word: v}); e.OK {
			n.Entry = e.Entry
		} else {
			bad = append(bad, key("entry")) // any, cli or sdk: other words are said, not guessed
		}
	}
	if (word == "attention" || word == "kind") && (n.Count > 0 || n.Max > 0 || n.Window != 0 || n.Before || n.When != "") {
		bad = append(bad, key("action")) // attention and kind read no counter: a threshold or a gate on one would say nothing
	}
	if word == "pop" && n.Max > 0 {
		bad = append(bad, key("max")) // a pop reads a queue, not a counter: a bound on its count would say nothing
	}
	if n.Count > 0 && n.Max > 0 && n.Max < n.Count {
		bad = append(bad, key("max")) // a max below the count never holds: the note could not act
	}
	return n, bad
}

// prefixes says whether a rag's words are kv prefixes: each ends in "/" and, that cut, is a key the kv would take, and
// none is under global/ (the notes are read project over global, and a global key counts under its bare prefix).
func prefixes(words string, syn Syntax) bool {
	for _, p := range strings.Fields(words) {
		k, ok := strings.CutSuffix(p, "/")
		if !ok || syn.CheckKey(k) != nil || strings.HasPrefix(p, syn.GlobalPrefix) {
			return false
		}
	}
	return true
}

// pushPrefix says whether a push's word is one kv prefix its items fit under: one trailing "/" dropped, a key the kv
// would take, and with global/ cut 1 to 3 segments, none empty, so <prefix>/<session8>/<seq> fits the store's depth.
func pushPrefix(words string, syn Syntax) bool {
	if len(strings.Fields(words)) != 1 {
		return false
	}
	p := strings.TrimSuffix(words, "/")
	segs := strings.Split(strings.TrimPrefix(p, syn.GlobalPrefix), "/")
	return p != syn.GlobalProject && syn.CheckKey(p) == nil && len(segs) <= syn.KVDepth-2 && !slices.Contains(segs, "")
}

func sorted(set map[string]bool) []string {
	var out []string
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
