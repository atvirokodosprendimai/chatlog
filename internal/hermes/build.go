// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hermes reads Hermes Agent's own session store (state.db) into exchanges, read-only. Build is the pure part:
// the messages of one session -> exchanges; Reader is the port onto the file. The words: _words.md.
package hermes

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// SourcePrefix marks every exchange read from Hermes: in its uuid and its source.
const SourcePrefix = "hermes:"

// Message is one row of Hermes's messages table, the columns chatlog reads.
type Message struct {
	ID         int64
	Role       string // user, assistant, tool, system
	Content    string
	ToolCallID string // a tool row: the call it answers
	ToolCalls  string // an assistant row: JSON list of calls
	UID        string // message_uid, stable for the row's life
	Time       time.Time
	Summary    bool // _compressed_summary: a summary Hermes put in the user's role
}

// Session is what the sessions table says of one session.
type Session struct {
	ID    string
	Cwd   string
	Ended bool
}

// BuildIn is one session's messages read from From on, ascending by id. Source names the file in each exchange.
type BuildIn struct {
	Source   string
	Session  Session
	From     int64
	Messages []Message
}

// BuildOut is what the messages made: the closed exchanges, the one still open, and the id the next read starts from.
type BuildOut struct {
	Closed []transcript.Exchange
	Open   *transcript.Exchange
	Next   int64
}

// Build turns one session's messages into exchanges. Pure: no clock, no file.
func Build(in BuildIn) BuildOut {
	out := BuildOut{Next: in.From}
	var cur *transcript.Exchange
	env := map[string]bool{} // call ids whose input names a dotenv file
	add := func(m Message, p transcript.Part) {
		if cur == nil {
			return
		}
		p.Text = redact.String(p.Text)
		cur.Parts = append(cur.Parts, p)
		cur.End = m.Time
	}
	for _, m := range in.Messages {
		out.Next = m.ID + 1
		switch {
		case m.Role == "user" && !m.Summary:
			if cur != nil {
				e := transcript.Finish(*cur)
				e.Closed = true
				out.Closed = append(out.Closed, e)
			}
			uid := SourcePrefix + m.UID
			if m.UID == "" {
				uid = fmt.Sprintf("%s%s:%d", SourcePrefix, in.Session.ID, m.ID)
			}
			cur = &transcript.Exchange{UUID: uid, Session: in.Session.ID, Cwd: in.Session.Cwd, Source: in.Source, Offset: m.ID,
				Time: m.Time, End: m.Time, Words: redact.String(strings.TrimSpace(text(m.Content)))}
		case m.Role == "user":
			add(m, transcript.Part{Kind: transcript.Machine, Text: text(m.Content)})
		case m.Role == "assistant":
			if t := strings.TrimSpace(text(m.Content)); t != "" {
				add(m, transcript.Part{Kind: transcript.Text, Text: t})
			}
			for _, c := range calls(m.ToolCalls) {
				p := transcript.Part{Kind: transcript.ToolCall, Name: c.name, Text: c.input, ID: c.id, Time: m.Time}
				if names := redact.DotenvNames(p.Text); len(names) > 0 {
					p.Text = redact.DotenvCall(names)
					env[c.id] = c.id != "" // a call with no id has no output to join: nothing else is dropped for it
				}
				add(m, p)
			}
		case m.Role == "tool":
			if cur == nil {
				continue
			}
			for i := len(cur.Parts) - 1; i >= 0; i-- {
				p := &cur.Parts[i]
				if p.Kind == transcript.ToolCall && p.ID == m.ToolCallID && m.ToolCallID != "" {
					if m.Time.After(p.Time) {
						p.Took = m.Time.Sub(p.Time)
					}
					break
				}
			}
			body := text(m.Content)
			if env[m.ToolCallID] {
				body = redact.DotenvOutput
			}
			add(m, transcript.Part{Kind: transcript.ToolOutput, Text: body, ID: m.ToolCallID})
		}
	}
	if cur == nil {
		return out
	}
	// The last exchange stays where the next read starts, ended or not: a row Hermes adds to it later (a tool result
	// written after ended_at, a resumed session) rebuilds it whole instead of falling before any exchange.
	e := transcript.Finish(*cur)
	e.Closed = in.Session.Ended
	out.Open = &e
	out.Next = e.Offset
	return out
}

// text reads a content column that is plain text or a JSON list of parts ({"type": "text", "text": ...}); an image is named.
func text(s string) string {
	if !strings.HasPrefix(strings.TrimSpace(s), "[") {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(s), &parts) != nil {
		return s
	}
	var b strings.Builder
	for _, p := range parts {
		switch {
		case p.Type == "text" || strings.HasSuffix(p.Type, "_text"): // text, input_text, output_text
			b.WriteString(p.Text)
		case strings.Contains(p.Type, "image"):
			b.WriteString("[image]")
		}
	}
	return b.String()
}

type call struct{ id, name, input string }

// calls reads an assistant's tool_calls: the OpenAI shape {id, function: {name, arguments}} or a flat {id, name,
// arguments}; arguments a JSON string or an object. A list that does not parse is kept whole as one call's input.
func calls(s string) []call {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var raw []struct {
		ID       string          `json:"id"`
		Name     string          `json:"name"`
		Args     json.RawMessage `json:"arguments"`
		Function *struct {
			Name string          `json:"name"`
			Args json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	if json.Unmarshal([]byte(s), &raw) != nil {
		return []call{{input: s}}
	}
	out := make([]call, 0, len(raw))
	for _, r := range raw {
		c := call{id: r.ID, name: r.Name}
		args := r.Args
		if r.Function != nil {
			c.name, args = r.Function.Name, r.Function.Args
		}
		c.input = input(args)
		out = append(out, c)
	}
	return out
}

// input shows a command as itself and anything else as its JSON, as a Claude tool call is shown.
func input(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil { // arguments as a JSON string holding JSON
		raw = json.RawMessage(s)
	}
	var in struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(raw, &in) == nil && in.Command != "" {
		return in.Command
	}
	return string(raw)
}
