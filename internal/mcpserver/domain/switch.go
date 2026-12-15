// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/mcpserver: over plain values it reads an on/off word, parses a `chatlog
// call` line, shapes a tool's answer into one line, encodes notes as replayable calls, reads the arguments of the kv
// tools and words the texts built from role values. It reads nothing and calls nothing outside; the MCP SDK, the
// store, the roles and the sockets reach it through internal/mcpserver/translate.go.
//
// Intent: the decisions of the stdio MCP server, testable offline. Invariants: std allowlist only; every exported func
// takes one In by value and returns one Out (and an error where it can fail); the error texts are the ones the
// package gave before the split. Promise: the same In gives the same Out.
package domain

import (
	"strconv"
	"strings"
)

// SwitchIn is an on/off word and where it came from: What is the thing switched, Flag the flag or variable that
// carried the word.
type SwitchIn struct {
	What, Flag, Word string
}

// SwitchOut is whether the switch is on, and a warning when the word is neither on nor off (the switch is then off).
type SwitchOut struct {
	On   bool
	Warn string
}

// Switch reads an on/off word: on, 1, true, yes or empty is on; off, 0, false, no is off, case and spaces ignored.
// Any other word is off with a warning: a word the server cannot read must never stop the MCP server and its tools.
func Switch(in SwitchIn) SwitchOut {
	switch strings.ToLower(strings.TrimSpace(in.Word)) {
	case "", "on", "1", "true", "yes":
		return SwitchOut{On: true}
	case "off", "0", "false", "no":
		return SwitchOut{}
	}
	return SwitchOut{Warn: "chatlog mcp: " + in.What + " is off: " + in.Flag + " " + strconv.Quote(in.Word) + " is not on or off"}
}
