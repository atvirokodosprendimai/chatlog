// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bytes"
	"encoding/json"
	"iter"
	"slices"
	"strings"
)

// Use is one tool call of a turn.
type Use struct {
	Name  string
	Input json.RawMessage
	ID    string // the tool_use id
}

// Turn is the last turn of a transcript: the prompt the user typed and the tool calls the assistant made after it, in order.
type Turn struct {
	Prompt string
	Uses   []Use
}

// InjectedIn is one user entry as the harness wrote it: its text and, when the transcript records it, who produced it.
type InjectedIn struct {
	Text      string   // the entry's text
	Origin    string   // origin.kind: "human" is the person
	HasOrigin bool     // the entry carries an origin; older transcripts do not, and then only the text can tell
	Scheduled bool     // the entry has a scheduledTaskId
	Machine   []string // text prefixes of other harnesses
}

type entry struct {
	Type      string `json:"type"`
	Sidechain bool   `json:"isSidechain"`
	Meta      bool   `json:"isMeta"`
	Origin    *struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Scheduled string `json:"scheduledTaskId"`
	Message   struct {
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			In          int `json:"input_tokens"`
			CacheRead   int `json:"cache_read_input_tokens"`
			CacheCreate int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// promptText is the text of a user entry: a string, or text blocks with no tool result among them. Whether the person
// typed it is the injected answer's (see typed).
func promptText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "tool_result":
			return "", false
		case "text":
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// typed is the text of a user entry the person typed: a prompt text that injected, the one answer for every reader,
// does not take for the harness's.
func typed(e entry, machine []string, injected func(InjectedIn) bool) (string, bool) {
	p, ok := promptText(e.Message.Content)
	if !ok {
		return "", false
	}
	in := InjectedIn{Text: p, HasOrigin: e.Origin != nil, Scheduled: e.Scheduled != "", Machine: machine}
	if e.Origin != nil {
		in.Origin = e.Origin.Kind
	}
	return p, injected == nil || !injected(in)
}

// TurnOfIn is a transcript's lines, last first, read lazily (the walk stops at the turn's prompt, so a long session is
// not read whole). Agent is set for a subagent's own transcript, whose every entry is marked a side chain: there they
// are the thread, not entries to pass over. Machine are other harnesses' text prefixes. Injected answers whether a user
// entry was put in the person's role by the harness (transcript.Injected, handed in by the shell).
type TurnOfIn struct {
	Lines    iter.Seq[[]byte]
	Agent    bool
	Machine  []string
	Injected func(InjectedIn) bool
}

// TurnOut is the last turn read; OK is false when the lines hold no prompt. Answer is the turn's last answer: the text
// of the assistant's entries after the turn's last tool call ("" none).
type TurnOut struct {
	Turn   Turn
	OK     bool
	Answer string
}

// TurnOf reads the last turn of a transcript: the prompt, every tool call after it, in order, and the last answer: the
// text blocks after the turn's last tool call (the walk is backwards: text is taken until the first tool call is met).
func TurnOf(in TurnOfIn) TurnOut {
	var t Turn
	var said string
	ok := false
	var uses []Use
	var answer []string // backwards, reversed at the end
	called := false     // a tool call was met: the text before it is no part of the last answer
	for line := range in.Lines {
		var e entry
		if json.Unmarshal(line, &e) != nil || e.Sidechain && !in.Agent || e.Meta {
			continue
		}
		switch e.Type {
		case "user":
			if p, isPrompt := typed(e, in.Machine, in.Injected); isPrompt {
				slices.Reverse(uses)
				slices.Reverse(answer)
				t, ok, said = Turn{Prompt: p, Uses: uses}, true, strings.Join(answer, "\n")
				return TurnOut{Turn: t, OK: ok, Answer: said}
			}
		case "assistant":
			var blocks []struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
				Text  string          `json:"text"`
			}
			if json.Unmarshal(e.Message.Content, &blocks) != nil {
				continue
			}
			for j := len(blocks) - 1; j >= 0; j-- { // the walk is backwards: the whole list is reversed at the end
				switch {
				case blocks[j].Type == "tool_use":
					uses = append(uses, Use{Name: blocks[j].Name, Input: blocks[j].Input, ID: blocks[j].ID})
					called = true
				case blocks[j].Type == "text" && !called:
					answer = append(answer, blocks[j].Text)
				}
			}
		}
	}
	return TurnOut{Turn: t, OK: ok, Answer: said}
}

// UsedIn is a transcript's lines, last first, read lazily.
type UsedIn struct{ Lines iter.Seq[[]byte] }

// UsedOut is the context a conversation holds now; 0 when the lines have no usage.
type UsedOut struct{ Tokens int }

// Used is the context a conversation holds now: the last main-thread assistant message's input, cache read and cache
// creation tokens. 0 when the lines have no usage.
func Used(in UsedIn) UsedOut {
	var n int
	for line := range in.Lines {
		if !bytes.Contains(line, []byte(`"usage"`)) {
			continue
		}
		var e entry
		if json.Unmarshal(line, &e) != nil || e.Type != "assistant" || e.Sidechain || e.Message.Usage == nil {
			continue
		}
		u := e.Message.Usage
		n = u.In + u.CacheRead + u.CacheCreate
		if n > 0 {
			break
		}
	}
	return UsedOut{Tokens: n}
}
