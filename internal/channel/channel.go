// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package channel makes `chatlog mcp` a Claude Code channel: every kv_queue push the server appends to its events file
// (queue-events.jsonl) and this session wants becomes one notifications/claude/channel, which starts a turn in an idle
// interactive session started with --dangerously-load-development-channels server:chatlog.
//
// It is the shell. The decisions are the pure T in internal/channel/domain: Translate (an event line, this session's
// filter) -> a notification or a reason to skip, the knowledge debounce, the knowledge window and where the finished
// lines of the file end. Around it sit three ports: the file (read from an offset), the watcher (wait until the file may
// have grown) and the sender (the MCP server's stdout); Run is the thin loop that joins them. translate.go maps the
// roles and the sibling packages into the domain In values.
package channel

import (
	"github.com/atvirokodosprendimai/chatlog/internal/channel/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// Method is the notification Claude Code listens for on a server that declares Capability.
const Method = "notifications/claude/channel"

// Capability is the experimental capability a channel server declares at initialize; its value is always {}.
const Capability = "claude/channel"

// CoordNotePrefix is the key prefix of the kv note that names the session coordinating an agent (fleet/coord/<name>).
const CoordNotePrefix = domain.CoordNotePrefix

// bornOnError is what a coordinator session's start is read as when the server cannot say: a clear, so the push is
// sent (a push is never lost on a doubt).
const bornOnError = "clear"

// Filter is what this session wants: its own project's events and the global ones, under one of the prefixes; and, when
// Knowledge is on, the knowledge lines (package knowpush): every one that names no scope, and a scope's only when the
// session's wake follows its node.
type Filter struct {
	// Projects are the names this session's project goes by: the key the server resolved and the name it was given
	// (an alias), so a line written before the server resolved names still matches.
	Projects []string
	// Prefixes are queue prefixes; "team/" takes team/x and team/x/y, never teamx.
	Prefixes []string
	// Knowledge takes the knowledge lines; Follows are the prefixes of the wake follow lines of both layers, the global
	// one and the project's (<scope><name>): the scopes whose knowledge this session hears in ModeAll.
	Knowledge bool
	Follows   []string
	// OwnFollows are the prefixes of the project's OWN wake follow lines alone, never the global layer's: the session's
	// own node is the scope node one of them names exactly (<scope><name>; a global/ spelling or a trailing / is the
	// same), and it is all that decides in ModeScoped. A shared node (a common one) that the project's own wake follows
	// exactly counts as own too: a known limit, for the owner to decide.
	OwnFollows []string
	// Mode is the knowledge mode (mode.go): ModeScoped takes only the lines scoped to this session's own node (OwnFollows),
	// whether or not Follows reaches it; any other value, the zero one too, is ModeAll (every line as above).
	Mode Mode
	// Roles say which prefix is the scope node's and where the knowledge window note sits (zero: the defaults).
	Roles system.Roles
	// Session is this session's own id (the env CLAUDE_CODE_SESSION_ID of Claude Code); "" when unknown: then an agent's
	// push is sent whoever coordinates the agent.
	Session string
}

// FollowsOut is what the question about the wake's follow lines answers: All the prefixes of both layers' lines (the
// filter's Follows), Own those of the project's own layer alone (the filter's OwnFollows).
type FollowsOut struct{ All, Own []string }

// Notification is the params of one notifications/claude/channel: Content is the body of the <channel> tag, each Meta
// entry an attribute (keys are identifiers: letters, digits and underscores).
type Notification = domain.Notification

// TranslateIn is one line of the events file and the session's filter.
type TranslateIn struct {
	Line   []byte
	Filter Filter
	// Coord is asked for the id of the session that coordinates agent <name> in a project ("" when none or unknown),
	// only for an agent/<name> line that passed the prefix and project checks and only when Filter.Session is set; nil:
	// no coordinator.
	Coord func(project, agent string) string
	// Born is asked for the SessionStart source of the coordinator session ("" when unknown), only when the coordinator
	// is not this session; nil: "" (see domain.Deliver).
	Born func(session string) string
}

// TranslateOut is the notification to send, or why the line is not sent (Skip is set and Send is false). Knowledge says
// the note is a knowledge piece, which the emitter may hold for a batch (debounce.go).
type TranslateOut = domain.TranslateOut

// Translate turns one event line into a notification when the filter wants it.
func Translate(in TranslateIn) TranslateOut { return domain.Translate(translateIn(in)) }

// ContentMax bounds the content in bytes: a push's item is at most 300, a line written by other hands is cut here.
const ContentMax = domain.ContentMax
