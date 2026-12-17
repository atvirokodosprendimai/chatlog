// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strconv"
	"strings"
)

// Call is one earlier call of the turn, as a deny looks back at it: the shell has made its text, description, command
// and command words as it makes an event's, and says whether the call is a recall or a scout (what lets a deny go).
type Call struct {
	ID          string
	Tool        string
	Text        string
	Description string
	Command     string
	Words       string
	Recall      bool
}

// Attention is the lines the hook made of the session's rows (the attention and neglected lines, how many top points
// there are) and what an answer lacks of them (Missing, by the answer at stop).
type Attention struct {
	Attention string
	Neglected string
	Top       int
	Missing   []string
}

// Kind is what the hook judged of the turn's last answer by its blocks' kinds (internal/stopkind): how many findings
// (Count) and the reason that carries them, "" when the answer passes.
type Kind struct {
	Reason string
	Count  int
}

// ActIn is the hits, the counts read after the write (whole by key, Windowed by key and window) and before it (Before,
// by key, for the notes with before), the turn so far (for a deny), what the hook found for each rag that acts, by the
// note's name, and the shell's helpers.
type ActIn struct {
	Hits     []Hit
	Counts   map[string]int64
	Windowed map[Read]int64
	Before   map[string]int64
	Turn     []Call
	HasTurn  bool
	// ToolUseID is this call's id: a call of the turn with it is not the last same call.
	ToolUseID string
	Found     map[string][]Found
	// Solved is, per rag name, the solutions of each key it says (ragsolved_words.md); a rag absent here had its edges
	// not read and says its keys as found, never as open.
	Solved map[string]map[string][]Solution
	// Prefix is the notes' prefix (<hooks>on/): a deny's and a block's marker names its note by it; Global is the prefix
	// of a global key.
	Prefix string
	Global string
	// StopHookActive is stop's: a Stop hook already blocked this turn, so no block note acts.
	StopHookActive bool
	Answer         string
	// Attention is nil when the rows or the notes were not read: an attention note then says nothing.
	Attention *Attention
	// Kind is nil when the hook did not judge the answer: a kind note then says nothing and writes no row.
	Kind *Kind
	// Fill makes a note's text of its vars; Seen ends a line with its seen count by its marker (nil: no count at all);
	// SeenHead is a message's marker by the one rule. The shell passes the sibling packages' pure functions.
	Fill     func(text string, vars map[string]string) string
	Seen     func(line, marker string) string
	SeenHead func(text string) string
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
	// Pops are the pop hits that matched (stop), in name order: the hook reads the queue of the first and may block with
	// its next item (docs/hooks.md, "pop PREFIX"); Act itself neither blocks for them nor records them as fired.
	Pops []Hit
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

// Acts says whether a hit's count holds: its when gate (if any) is 1 or more after the write, and its count (CountIn,
// read once) is at the threshold or over (no threshold: any) and at the max or under (no max: any).
func (h Hit) Acts(counts map[string]int64, windowed map[Read]int64, before map[string]int64) bool {
	if h.When != "" && counts[h.When] < 1 {
		return false
	}
	c := h.CountIn(counts, windowed, before)
	return (h.Note.Count == 0 || c >= h.Note.Count) && (h.Note.Max == 0 || c <= h.Note.Max)
}

// Act answers the hits.
func Act(in ActIn) ActOut {
	var out ActOut
	var says []string
	seen := func(line, marker string) string {
		if in.Seen == nil {
			return line
		}
		return in.Seen(line, marker)
	}
	hooks := strings.TrimSuffix(in.Prefix, NotesDir)
	for _, h := range in.Hits {
		count := h.CountIn(in.Counts, in.Windowed, in.Before)
		if !h.Acts(in.Counts, in.Windowed, in.Before) {
			continue
		}
		text := in.Fill(h.Note.Text, map[string]string{"count": strconv.FormatInt(count, 10), "key": Clip(h.KeyText, 200)})
		action := h.Note.Action
		head := "chatlog " + in.Prefix + h.Note.Event + "/" + h.Note.Name + ":" // a deny's and a block's marker
		switch action {
		case "say":
			says = append(says, seen(text, sayMarker(h.Note.Text, text, in.SeenHead)))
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
			keys := Pick(PickIn{Found: found, Prefixes: h.Note.Rag, MinScore: h.Note.MinScore, Hooks: hooks, Global: in.Global})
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
				says, action = append(says, seen(text, sayMarker(h.Note.Text, text, in.SeenHead))), "miss"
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
				count = int64(in.Attention.Top)
				break
			}
			if in.StopHookActive {
				continue // a Stop hook already blocked this turn: the answer is not checked twice
			}
			miss := in.Attention.Missing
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
		case "kind":
			if in.Kind == nil || in.StopHookActive {
				continue // not judged, or a Stop hook already blocked this turn: the answer is not judged twice
			}
			count = int64(in.Kind.Count)
			switch {
			case in.Kind.Reason == "":
			case h.Note.Mode == "block" && out.Block == "":
				out.Block = seen(head+" "+in.Kind.Reason, head)
				action = "block"
			default:
				action = "kind-miss" // log: the row is the verdict, the stop passes
			}
		case "push":
			out.Pushes = append(out.Pushes, h)
		case "pop":
			out.Pops = append(out.Pops, h)
			continue // fired only when it blocks: the hook writes that row (its cursors), not every stop that passes
		}
		out.Fired = append(out.Fired, Fired{Event: h.Note.Event, Name: h.Note.Name, Action: action, Hash: h.Hash, Count: count})
	}
	out.Context = strings.Join(says, "\n")
	return out
}

// seenMinMarker is the fewest bytes (spaces trimmed) of fixed text a say marker is taken from: a shorter one ("a ", "no ")
// would match entries that are not this note's.
const seenMinMarker = 8

// sayMarker is a say or miss line's seen marker: the first fixed part of the note's text (between its {vars}) whose head
// (seenHead: up to its first ": ") has seenMinMarker bytes or more; when none has, the filled line's own head, which
// holds the vars' values: such a note's count then grows only while they stay the same.
func sayMarker(note, line string, seenHead func(string) string) string {
	for s := note; s != ""; {
		part, after, found := strings.Cut(s, "{")
		if m := seenHead(part); len(strings.TrimSpace(m)) >= seenMinMarker {
			return m
		}
		if !found {
			break
		}
		_, s, _ = strings.Cut(after, "}")
	}
	return seenHead(line)
}

// passes says whether a deny lets the call through: no turn was read (no judgement without it), or a recall tool or a
// scout agent ran after the turn's last call of the same key (any in the turn when it holds none); this call itself,
// when the transcript has it already, is not that last call, and neither is a recall or scout call (a note that matches
// every call would else count the recall as the last call and never pass). The match is the note's own (matches).
func passes(in ActIn, h Hit) bool {
	if !in.HasTurn {
		return true
	}
	last := -1
	for i, c := range in.Turn {
		if c.ID != "" && c.ID == in.ToolUseID || c.Recall {
			continue
		}
		m := MatchIn{Event: h.Note.Event, Tool: c.Tool, Text: c.Text, Description: c.Description, Command: c.Command, Words: c.Words}
		if h.Note.matches(m) && keyText(h.Note, c.Tool, c.Text, c.Text) == h.KeyText {
			last = i
		}
	}
	return slices.ContainsFunc(in.Turn[last+1:], func(c Call) bool { return c.Recall })
}
