// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hookon reads the hook notes, hook/on/<event>/<name> (docs/hooks.md, "Hook notes"): a note that says what a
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

	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

// Prefix is where the hook notes live: hook/on/<event>/<name> turns one on, hook/on/<event>/<name>/<param> tunes it.
const Prefix = "hook/on/"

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
	Err           string         // posttool: "yes" (the call failed), "no", or "" (any)
	Key           string         // what the counter is kept by: input, tool or none
	Counter       string         // the counter's name: the note's own unless set
	Count         int64          // the note acts only when its counter is this or more; 0: no threshold
	Window        time.Duration  // a reading note's count is over the last Window by the hook's clock; 0: the whole total
	Action        string         // say, deny, inc, dec or reset
	Text          string         // say and deny: the text; inc, dec, reset: the kv key named, "" for the note's own counter
}

// ParseIn is the notes a hook read (any keys; only hook/on/ ones are looked at).
type ParseIn struct {
	KVs []store.KV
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
	for _, e := range in.KVs {
		rest, ok := strings.CutPrefix(e.Key, Prefix)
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
		n, nb := read(event, name, r.params)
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
		return toolEvent(event)
	case "out":
		return event == "posttool" || event == "denied"
	case "err":
		return event == "posttool"
	case "in", "key", "counter", "count", "window", "action":
		return true
	}
	return false
}

// read builds one note that is on from its parameters; bad names the parameter keys whose value does not read.
func read(event, name string, p map[string]string) (Note, []string) {
	n := Note{Event: event, Name: name, Key: "input", Counter: name}
	var bad []string
	key := func(param string) string { return Prefix + event + "/" + name + "/" + param }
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
	n.Tool, n.In, n.Out = rx("tool", gate.ToolRX), rx("in", gate.InputRX), rx("out", gate.InputRX)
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
		if v == "input" || v == "none" || v == "tool" && toolEvent(event) {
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
	case word == "say" && rest != "", word == "deny" && rest != "" && event == "pretool":
		n.Action, n.Text = word, rest
	case moving(word) && len(strings.Fields(rest)) <= 1 && (rest == "" || store.CheckKey(rest) == nil):
		n.Action, n.Text = word, rest
		if n.Count > 0 {
			bad = append(bad, key("count")) // the count is read after the one write: a move cannot wait on it
		}
		if n.Window != 0 {
			bad = append(bad, key("window")) // the moves stay plain incs: a window is how a reading note reads them
		}
	default:
		bad = append(bad, key("action"))
	}
	return n, bad
}

func sorted(set map[string]bool) []string {
	var out []string
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// MatchIn is one event: its note word (Events), the call or the prompt, and the notes on.
type MatchIn struct {
	Event   string
	Tool    string          // tool events: the tool name
	Input   json.RawMessage // tool events: the tool's input
	Prompt  string          // prompt: the prompt; stop, substop: the turn's prompt
	Result  string          // posttool: the result text, or the failure's error; denied: the classifier's reason
	Failed  bool            // posttool: the call failed (PostToolUseFailure)
	Session string
	Notes   []Note
}

// Hit is one note that matched: its key text, the text's hash and the kv key it reads or moves ("" none).
type Hit struct {
	Note    Note
	KeyText string
	Hash    string
	Key     string
}

// MatchOut is what one event's notes ask: the hits by name, the counter moves and resets for the one write, and the
// keys whose counts to read after it: whole (Keys) or over a window (Windows, by key then window).
type MatchOut struct {
	Hits    []Hit
	Moves   map[string]int64
	Resets  []string
	Keys    []string
	Windows []Read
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
	free := in.Event == "pretool" && (gate.Loosens(gate.LoosensIn{Tool: in.Tool, Input: in.Input, Prefix: Prefix, Segments: 2}) ||
		gate.Recalled(gate.RecalledIn{Turn: know.Turn{Uses: []know.Use{{Name: in.Tool, Input: in.Input}}}, Recall: gate.ActRecall().Recall, Scouts: gate.ActRecall().Scouts}))
	session := sessionRX.MatchString(in.Session)
	reset, keys, windows := map[string]bool{}, map[string]bool{}, map[Read]bool{}
	for _, n := range in.Notes {
		if n.Event != in.Event || !n.matches(in, text) || n.Action == "deny" && free {
			continue
		}
		kt := keyText(n, in.Tool, text)
		h := Hit{Note: n, KeyText: kt, Hash: hash(kt)}
		switch {
		case moving(n.Action) && n.Text != "":
			h.Key = n.Text
		case session:
			h.Key = "counter/hook/" + n.Counter + "/" + in.Session + "/" + h.Hash
		case n.Count > 0 || moving(n.Action):
			continue // it needs its own counter and has none: it passes
		}
		out.Hits = append(out.Hits, h)
		switch {
		case h.Key != "" && n.Window > 0:
			windows[Read{Key: h.Key, Window: n.Window}] = true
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
	out.Resets, out.Keys = sorted(reset), sorted(keys)
	for w := range windows {
		out.Windows = append(out.Windows, w)
	}
	slices.SortFunc(out.Windows, func(a, b Read) int {
		return cmp.Or(strings.Compare(a.Key, b.Key), cmp.Compare(a.Window, b.Window))
	})
	slices.SortFunc(out.Hits, func(a, b Hit) int { return strings.Compare(a.Note.Name, b.Note.Name) })
	return out
}

// matches says whether a note's conditions hold for the event; text is what in is matched against.
func (n Note) matches(in MatchIn, text string) bool {
	if n.Tool != nil && !n.Tool.MatchString(in.Tool) || n.In != nil && !n.In.MatchString(text) {
		return false
	}
	if n.Err == "yes" && !in.Failed || n.Err == "no" && in.Failed {
		return false
	}
	return n.Out == nil || n.Out.MatchString(in.Result)
}

// keyText is what a note's counter is kept by: the matched text with whitespace runs made one space, the tool name, or
// nothing (one counter per session).
func keyText(n Note, tool, text string) string {
	switch n.Key {
	case "tool":
		return tool
	case "none":
		return ""
	}
	return strings.Join(strings.Fields(text), " ")
}

// hash is the first 16 hex of the sha256 of a key text.
func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}

// ActIn is the hits, the counts read after the write (whole by key, Windowed by key and window), and the turn so far
// (for a deny).
type ActIn struct {
	Hits      []Hit
	Counts    map[string]int64
	Windowed  map[Read]int64
	Turn      know.Turn
	HasTurn   bool
	ToolUseID string
}

// Fired is one note that acted: one row in chatlog events.
type Fired struct {
	Event, Name, Action, Hash string
	Count                     int64
}

// ActOut is what the hits answer: the say texts joined, the first deny, the notes that acted.
type ActOut struct {
	Context, Deny string
	Fired         []Fired
}

// Act answers the hits.
func Act(in ActIn) ActOut {
	var out ActOut
	var says []string
	for _, h := range in.Hits {
		count := in.Counts[h.Key]
		if h.Note.Window > 0 {
			count = in.Windowed[Read{Key: h.Key, Window: h.Note.Window}]
		}
		if h.Note.Count > 0 && count < h.Note.Count {
			continue
		}
		text := strings.NewReplacer("{count}", strconv.FormatInt(count, 10), "{key}", tei.Clip(h.KeyText, 200)).Replace(h.Note.Text)
		switch h.Note.Action {
		case "say":
			says = append(says, text)
		case "deny":
			if out.Deny != "" || passes(in, h) {
				continue
			}
			out.Deny = "chatlog " + Prefix + h.Note.Event + "/" + h.Note.Name + ": " + text
		}
		out.Fired = append(out.Fired, Fired{Event: h.Note.Event, Name: h.Note.Name, Action: h.Note.Action, Hash: h.Hash, Count: count})
	}
	out.Context = strings.Join(says, "\n")
	return out
}

// passes says whether a deny lets the call through: no turn was read (no judgement without it), or a recall tool or a
// scout agent ran after the turn's last call of the same key (any in the turn when it holds none); this call itself,
// when the transcript has it already, is not that last call, and neither is a recall or scout call (a note that matches
// every call would else count the recall as the last call and never pass). The match is the note's own (matches).
func passes(in ActIn, h Hit) bool {
	if !in.HasTurn {
		return true
	}
	r := gate.ActRecall()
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
		if h.Note.matches(MatchIn{Event: h.Note.Event, Tool: u.Name, Input: u.Input}, t) && keyText(h.Note, u.Name, t) == h.KeyText {
			last = i
		}
	}
	return recall(uses[last+1:])
}
