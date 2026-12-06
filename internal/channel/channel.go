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
	return TranslateOut{}
}
