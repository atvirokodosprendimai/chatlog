// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/hermes: the rows of one Hermes session -> exchanges, a tool_calls column -> calls,
// the project a profile is filed under, the Hermes clock -> a time. No file, no clock, no redaction: the shell (internal/hermes)
// translates the rows in, decides what is a dotenv call before Build runs, and redacts and finishes what Build returns.
// It imports only the standard allowlist.
package domain

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// SourcePrefix marks every exchange read from Hermes: in its uuid and its source.
const SourcePrefix = "hermes:"

// Kind says what a step inside an exchange is.
type Kind int

// The kinds of a Part.
const (
	Text Kind = iota
	ToolCall
	ToolOutput
	Machine
)

// Part is one step between the user's words and the answer.
type Part struct {
	Kind Kind
	Name string // the tool's name for a ToolCall
	Text string
	ID   string        // the call id, joining a call to its result
	Time time.Time     // a ToolCall's start
	Took time.Duration // a ToolCall's duration: its result's time minus its start; 0 while no result came
}

// Exchange is one message of the user's and everything up to the next one. Its text is not redacted and no part is yet
// its answer: the shell does both.
type Exchange struct {
	UUID    string
	Session string
	Cwd     string
	Source  string
	Offset  int64
	Time    time.Time
	End     time.Time
	Words   string
	Parts   []Part
	Closed  bool
}

// Call is one tool call of an assistant row. Dotenv is what the shell put in place of Input when the input names a dotenv
// file ("" when it names none): then the call's own output is not kept either.
type Call struct {
	ID, Name, Input, Dotenv string
}

// Message is one row of Hermes's messages table, its calls already read.
type Message struct {
	ID         int64
	Role       string // user, assistant, tool, system
	Content    string
	ToolCallID string // a tool row: the call it answers
	Calls      []Call // an assistant row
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

// BuildIn is one session's messages read from From on, ascending by id. Source names the file in each exchange; DotenvOutput
// is what the output of a dotenv call becomes.
type BuildIn struct {
	Source       string
	Session      Session
	From         int64
	Messages     []Message
	DotenvOutput string
}

// BuildOut is what the messages made: the closed exchanges, the one still open, and the id the next read starts from.
type BuildOut struct {
	Closed []Exchange
	Open   *Exchange
	Next   int64
}

// Build turns one session's messages into exchanges.
func Build(in BuildIn) BuildOut {
	out := BuildOut{Next: in.From}
	var cur *Exchange
	env := map[string]bool{} // call ids whose input names a dotenv file
	add := func(m Message, p Part) {
		if cur == nil {
			return
		}
		cur.Parts = append(cur.Parts, p)
		cur.End = m.Time
	}
	for _, m := range in.Messages {
		out.Next = m.ID + 1
		switch {
		case m.Role == "user" && !m.Summary:
			if cur != nil {
				e := *cur
				e.Closed = true
				out.Closed = append(out.Closed, e)
			}
			uid := SourcePrefix + m.UID
			if m.UID == "" {
				uid = fmt.Sprintf("%s%s:%d", SourcePrefix, in.Session.ID, m.ID)
			}
			cur = &Exchange{UUID: uid, Session: in.Session.ID, Cwd: in.Session.Cwd, Source: in.Source, Offset: m.ID,
				Time: m.Time, End: m.Time, Words: strings.TrimSpace(text(m.Content))}
		case m.Role == "user":
			add(m, Part{Kind: Machine, Text: text(m.Content)})
		case m.Role == "assistant":
			if t := strings.TrimSpace(text(m.Content)); t != "" {
				add(m, Part{Kind: Text, Text: t})
			}
			for _, c := range m.Calls {
				p := Part{Kind: ToolCall, Name: c.Name, Text: c.Input, ID: c.ID, Time: m.Time}
				if c.Dotenv != "" {
					p.Text = c.Dotenv
					env[c.ID] = c.ID != "" // a call with no id has no output to join: nothing else is dropped for it
				}
				add(m, p)
			}
		case m.Role == "tool":
			if cur == nil {
				continue
			}
			for i := len(cur.Parts) - 1; i >= 0; i-- {
				p := &cur.Parts[i]
				if p.Kind == ToolCall && p.ID == m.ToolCallID && m.ToolCallID != "" {
					if m.Time.After(p.Time) {
						p.Took = m.Time.Sub(p.Time)
					}
					break
				}
			}
			body := text(m.Content)
			if env[m.ToolCallID] {
				body = in.DotenvOutput
			}
			add(m, Part{Kind: ToolOutput, Text: body, ID: m.ToolCallID})
		}
	}
	if cur == nil {
		return out
	}
	// The last exchange stays where the next read starts, ended or not: a row Hermes adds to it later (a tool result
	// written after ended_at, a resumed session) rebuilds it whole instead of falling before any exchange.
	e := *cur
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

// CallsIn is the tool_calls column of an assistant row.
type CallsIn struct {
	Raw string
}

// CallsOut is the calls of that column, in order; Dotenv is left empty for the shell to fill.
type CallsOut struct {
	Calls []Call
}

// Calls reads an assistant's tool_calls: the OpenAI shape {id, function: {name, arguments}} or a flat {id, name,
// arguments}; arguments a JSON string or an object. A list that does not parse is kept whole as one call's input.
func Calls(in CallsIn) CallsOut {
	s := in.Raw
	if strings.TrimSpace(s) == "" {
		return CallsOut{}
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
		return CallsOut{Calls: []Call{{Input: s}}}
	}
	out := make([]Call, 0, len(raw))
	for _, r := range raw {
		c := Call{ID: r.ID, Name: r.Name}
		args := r.Args
		if r.Function != nil {
			c.Name, args = r.Function.Name, r.Function.Args
		}
		c.Input = input(args)
		out = append(out, c)
	}
	return CallsOut{Calls: out}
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

// ProjectIn is what names a profile's project: the text of its chatlog.json (nil when it has none), the last element of the
// profile's directory ("/" for the root) and the suffix of the agent_suffix role.
type ProjectIn struct {
	Config []byte
	Base   string
	Suffix string
}

// ProjectOut is the project a profile is filed under.
type ProjectOut struct {
	Name string
}

// Project is the project the Hermes provider writes this profile's notes under, the rule its initialize() keeps
// (packaging/hermes-plugin/chatlog/__init__.py; a change there changes this): the "project" of chatlog.json, else the
// profile's name and suffix, hermes and suffix for the default home ~/.hermes.
func Project(in ProjectIn) ProjectOut {
	var cfg struct {
		Project string `json:"project"`
	}
	if json.Unmarshal(in.Config, &cfg) == nil && cfg.Project != "" {
		return ProjectOut{Name: cfg.Project}
	}
	if in.Base != ".hermes" && in.Base != "." && in.Base != "/" {
		return ProjectOut{Name: in.Base + in.Suffix}
	}
	return ProjectOut{Name: "hermes" + in.Suffix}
}

// GlobEscapeIn is a literal path.
type GlobEscapeIn struct {
	Path string
}

// GlobEscapeOut is the path with its glob characters quoted.
type GlobEscapeOut struct {
	Path string
}

// GlobEscape quotes the glob characters of a literal path.
func GlobEscape(in GlobEscapeIn) GlobEscapeOut {
	var b strings.Builder
	for _, r := range in.Path {
		if strings.ContainsRune(`*?[\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return GlobEscapeOut{Path: b.String()}
}

// UnixIn is Hermes's REAL seconds since the epoch.
type UnixIn struct {
	Seconds float64
}

// UnixOut is that moment in UTC, to the microsecond.
type UnixOut struct {
	Time time.Time
}

// Unix turns Hermes's REAL seconds into a time, to the microsecond.
func Unix(in UnixIn) UnixOut {
	sec, frac := math.Modf(in.Seconds)
	return UnixOut{Time: time.Unix(int64(sec), int64(math.Round(frac*1e6))*1e3).UTC()}
}
