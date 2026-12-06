// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package channel makes `chatlog mcp` a Claude Code channel: every kv_queue push the server appends to its events file
// (queue-events.jsonl) and this session wants becomes one notifications/claude/channel, which starts a turn in an idle
// interactive session started with --dangerously-load-development-channels server:chatlog.
//
// The domain is one pure step, Translate: (an event line, this session's filter) -> a notification or a reason to skip.
// Around it sit three ports: the file (read from an offset), the watcher (wait until the file may have grown) and the
// sender (the MCP server's stdout); Run is the thin loop that joins them.
package channel

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Method is the notification Claude Code listens for on a server that declares Capability.
const Method = "notifications/claude/channel"

// Capability is the experimental capability a channel server declares at initialize; its value is always {}.
const Capability = "claude/channel"

// Filter is what this session wants: its own project's events and the global ones, under one of the prefixes.
type Filter struct {
	// Projects are the names this session's project goes by: the key the server resolved and the name it was given
	// (an alias), so a line written before the server resolved names still matches.
	Projects []string
	// Prefixes are queue prefixes; "agent/" takes agent/x and agent/x/y, never agentx.
	Prefixes []string
}

// Notification is the params of one notifications/claude/channel: Content is the body of the <channel> tag, each Meta
// entry an attribute (keys are identifiers: letters, digits and underscores).
type Notification struct {
	Content string            `json:"content"`
	Meta    map[string]string `json:"meta"`
}

// TranslateIn is one line of the events file and the session's filter.
type TranslateIn struct {
	Line   []byte
	Filter Filter
}

// TranslateOut is the notification to send, or why the line is not sent (Skip is set and Send is false).
type TranslateOut struct {
	Send bool
	Note Notification
	Skip string
}

// Translate turns one event line into a notification when the filter wants it.
func Translate(in TranslateIn) TranslateOut {
	if len(bytes.TrimSpace(in.Line)) == 0 {
		return TranslateOut{Skip: "an empty line"}
	}
	var e event
	if err := json.Unmarshal(in.Line, &e); err != nil {
		return TranslateOut{Skip: "not an event line: " + err.Error()}
	}
	if e.Prefix == "" {
		return TranslateOut{Skip: "the line names no prefix"}
	}
	if !slices.ContainsFunc(in.Filter.Prefixes, func(p string) bool { return under(e.Prefix, p) }) {
		return TranslateOut{Skip: "prefix " + e.Prefix + " is not listed"}
	}
	global := strings.HasPrefix(e.Prefix, store.GlobalPrefix) || e.Project == store.GlobalProject
	// an empty project names no project: a filter that holds "" (a resolver that answered nothing) never takes it
	if !global && (e.Project == "" || !slices.Contains(in.Filter.Projects, e.Project)) {
		return TranslateOut{Skip: "another project's event (" + e.Project + ")"}
	}
	item := e.Item
	if item == "" {
		item = e.Key // a line from a server that did not write the item yet
	}
	seq := strconv.Itoa(e.Seq)
	return TranslateOut{Send: true, Note: Notification{
		Content: oneLine.Replace(e.Prefix + " " + seq + " " + item),
		Meta:    map[string]string{"prefix": e.Prefix, "seq": seq, "key": e.Key, "project": e.Project},
	}}
}

// event is one line of the events file as this package reads it (kvq writes it; an unknown field is ignored).
type event struct {
	Project string `json:"project"`
	Prefix  string `json:"prefix"`
	Seq     int    `json:"seq"`
	Key     string `json:"key"`
	Item    string `json:"item"`
}

// under says whether prefix is p or below it, on a segment boundary; an empty p names nothing.
func under(prefix, p string) bool {
	p = strings.TrimSuffix(p, "/")
	return p != "" && (prefix == p || strings.HasPrefix(prefix, p+"/"))
}

// oneLine keeps the content one line: a push refuses line breaks, but a line in the file is not trusted to have come
// through a push.
var oneLine = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")
