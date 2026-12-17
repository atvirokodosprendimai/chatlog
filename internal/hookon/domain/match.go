// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

// MatchIn is one event: its note word, what the notes read of it, the notes on. The shell has done what needs a sibling
// package: Text is the call's text (the prompt for a prompt event), Command a Bash call's command and Words its command
// words (read only when a note matches command with an in), Free that a deny never refuses this call.
type MatchIn struct {
	Event        string
	Tool         string // tool events: the tool name
	Text         string // tool events: the call's text; prompt, stop, substop: the prompt
	Result       string // posttool: the result text, or the failure's error; denied: the classifier's reason
	Failed       bool   // posttool: the call failed
	Description  string // a Bash call's description, "" none
	Tools        []string
	ToolsUnknown bool // stop: the turn could not be read; a note's tool then holds
	Answer       string
	Command      string
	Words        string
	Session      string
	AgentID      string // the subagent that makes the call, "" for the main thread's (prompt and stop events have none)
	Entrypoint   string // the session's CLAUDE_CODE_ENTRYPOINT as the hook read it (client env, or the forwarded field), "" unknown
	Notes        []Note
	Free         bool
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
	text := in.Text
	session := sessionRX.MatchString(in.Session)
	reset, keys, windows, before := map[string]bool{}, map[string]bool{}, map[Read]bool{}, map[string]bool{}
	for _, n := range in.Notes {
		if n.Event != in.Event || !ActorActs(ActorActsIn{Actor: n.Actor, AgentID: in.AgentID}).Acts || !EntryActs(EntryActsIn{Entry: n.Entry, Entrypoint: in.Entrypoint}).Acts || !n.matches(in) || (n.Action == "deny" || n.DenyRag) && in.Free {
			continue
		}
		q := text
		if in.Event == "pretool" && in.Tool == "Bash" && in.Description != "" {
			q = in.Description + " " + text // the call's intent first, then its command
		}
		if in.Failed && Similar(Clip(in.Result, MaxSimilar)) != "" { // a blank error, or one of only numbers: every such failure would share one key
			q = in.Result
		}
		kt := keyText(n, in.Tool, text, q)
		h := Hit{Note: n, KeyText: kt, Hash: hash(kt), Query: Similar(Clip(q, MaxQuery))}
		switch {
		case n.Action == "pop":
			// a pop keeps no counter: what it reads is the agent's queue, after the hook's own match
		case moving(n.Action) && n.Text != "":
			h.Key = n.Text
		case n.Action == "attention" || n.Action == "kind":
			// they read the session's rows or the turn, no counter of their own
		case session:
			h.Key = "counter/hook/" + n.Counter + "/" + in.Session + "/" + h.Hash
		case n.Count > 0 || n.Max > 0 || moving(n.Action) || n.Action == "push":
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

// matches says whether a note's conditions hold for the event; the text in is matched against is in.Text, unless the
// note matches command: then in and notin read the command words of the call's Bash command, and a call with none never
// matches.
func (n Note) matches(in MatchIn) bool {
	text := in.Text
	switch {
	case n.Event == "stop":
		// at stop the tool is one the turn called, any of them; a turn that could not be read (ToolsUnknown) holds the
		// note's tool: a verdict, never a silent pass
		if n.Tool != nil && !in.ToolsUnknown && !slices.ContainsFunc(in.Tools, n.Tool.MatchString) {
			return false
		}
	case n.Tool != nil && !n.Tool.MatchString(in.Tool):
		return false
	}
	if n.Answer != nil && !n.Answer.MatchString(in.Answer) || n.NotAnswer != nil && n.NotAnswer.MatchString(in.Answer) {
		return false
	}
	if n.Command {
		if in.Command == "" {
			return false
		}
		if n.In != nil || n.NotIn != nil {
			text = in.Words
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
		return Similar(Clip(query, MaxSimilar)) // the regexes read at most 64 KB of a huge error
	}
	return strings.Join(strings.Fields(text), " ")
}

// hash is the first 16 hex of the sha256 of a key text.
func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}
