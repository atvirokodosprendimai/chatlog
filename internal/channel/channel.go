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
	"unicode"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Method is the notification Claude Code listens for on a server that declares Capability.
const Method = "notifications/claude/channel"

// Capability is the experimental capability a channel server declares at initialize; its value is always {}.
const Capability = "claude/channel"

// Filter is what this session wants: its own project's events and the global ones, under one of the prefixes; and, when
// Knowledge is on, the knowledge lines (package knowpush): every one that names no scope, and a scope's only when the
// session's wake follows its node.
type Filter struct {
	// Projects are the names this session's project goes by: the key the server resolved and the name it was given
	// (an alias), so a line written before the server resolved names still matches.
	Projects []string
	// Prefixes are queue prefixes; "team/" takes team/x and team/x/y, never teamx.
	Prefixes []string
	// Knowledge takes the knowledge lines; Follows are the prefixes of the project's wake follow lines (<scope><name>).
	Knowledge bool
	Follows   []string
	// Mode is the knowledge mode (mode.go): ModeScoped takes only the lines scoped to this session's own node, a follow
	// line that is exactly <scope><name>; any other value, the zero one too, is ModeAll (every line as above).
	Mode Mode
	// Roles say which prefix is the scope node's and where the knowledge window note sits (zero: the defaults).
	Roles system.Roles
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

// TranslateOut is the notification to send, or why the line is not sent (Skip is set and Send is false). Knowledge says
// the note is a knowledge piece, which the emitter may hold for a batch (debounce.go).
type TranslateOut struct {
	Send      bool
	Note      Notification
	Skip      string
	Knowledge bool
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
	// a knowledge line carries its kind; a queue a user named "knowledge" has none and stays a queue push
	if e.Prefix == knowpush.Prefix && e.Kind != "" {
		return knowledge(e, in.Filter)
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
		Content: content(e.Prefix + " " + seq + " " + item),
		Meta:    map[string]string{"prefix": attr(e.Prefix), "seq": seq, "key": attr(e.Key), "project": attr(e.Project)},
	}}
}

// knowledge translates a knowledge line: "knowledge: <key> - <head>" with the key and the kind as meta. In ModeScoped only a
// line scoped to the session's own node goes; in any other mode every unscoped line and a followed scope's line go.
func knowledge(e event, f Filter) TranslateOut {
	switch {
	case !f.Knowledge:
		return TranslateOut{Skip: "knowledge is off"}
	case e.Project != store.GlobalProject:
		return TranslateOut{Skip: "a knowledge line of a project (" + e.Project + "): only global notes are pushed"}
	case e.Key == "":
		return TranslateOut{Skip: "a knowledge line names no key"}
	case f.Mode == ModeScoped && !slices.ContainsFunc(e.Scopes, func(s string) bool { return ownNode(f.Roles, f.Follows, s) }):
		return TranslateOut{Skip: "knowledge mode scoped: the line is not scoped to this session's own node (scopes: " + strings.Join(e.Scopes, ", ") + ")"}
	case len(e.Scopes) > 0 && !slices.ContainsFunc(e.Scopes, func(s string) bool { return knowpush.Followed(f.Roles, f.Follows, s) }):
		return TranslateOut{Skip: "scoped knowledge (" + strings.Join(e.Scopes, ", ") + ") this session's wake does not follow"}
	}
	item := e.Item
	if item == "" {
		item = knowpush.Line(e.Key, "")
	}
	return TranslateOut{Send: true, Knowledge: true, Note: Notification{
		Content: content(item),
		Meta:    map[string]string{"key": attr(e.Key), "kind": attr(e.Kind)},
	}}
}

// ContentMax bounds the content in bytes: a push's item is at most 300, a line written by other hands is cut here.
const ContentMax = 1024

// attrMax bounds a meta value in bytes.
const attrMax = 200

// content is the tag's body as the model reads it: one line, no control characters, no angle brackets that could read as
// the tag's own end or a new tag (they become ‹ ›), at most ContentMax bytes (cut on a character, marked …). The line in
// the file is not trusted to have come through a push, which refuses line breaks already.
func content(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '<':
			r = '‹'
		case r == '>':
			r = '›'
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			r = ' '
		}
		if b.Len()+utf8.RuneLen(r) > ContentMax {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// attr is a meta value as an attribute of the tag: the characters a prefix, key or project is made of (letters, digits and
// . _ : / @ -), any other one becomes _, at most attrMax bytes. A global push's project is any name the pusher gave.
func attr(s string) string {
	out := []byte(s)
	for i, c := range out {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("._:/@-", c) >= 0) {
			out[i] = '_'
		}
	}
	return string(out[:min(len(out), attrMax)])
}

// event is one line of the events file as this package reads it (kvq writes it; an unknown field is ignored). The
// scopes travel under kvq's field name.
type event struct {
	Project string   `json:"project"`
	Prefix  string   `json:"prefix"`
	Seq     int      `json:"seq"`
	Key     string   `json:"key"`
	Item    string   `json:"item"`
	Kind    string   `json:"kind"`
	Scopes  []string `json:"islands"`
}

// under says whether prefix is p or below it, on a segment boundary; an empty p names nothing.
func under(prefix, p string) bool {
	p = strings.TrimSuffix(p, "/")
	return p != "" && (prefix == p || strings.HasPrefix(prefix, p+"/"))
}
