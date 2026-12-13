// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package system is the one place chatlog asks which prefix, list, word or text plays a role (docs/system.md). The
// shell keeps the API every caller uses; the role tables, Resolve, Check and Fill are the pure T in internal/system/domain,
// and the types here are aliases of its types. internal/system/system_words.md says each branch in words.
package system

import "github.com/atvirokodosprendimai/chatlog/internal/system/domain"

// Root is the fixed prefix of every role and text note; TextRoot the prefix of the texts under it. None is the explicit
// "none" of an optional role: a stored kv value is never empty.
const (
	Root     = domain.Root
	TextRoot = domain.TextRoot
	None     = domain.None
)

// Kind is how a role's value is read.
type Kind = domain.Kind

const (
	KindPrefix   = domain.KindPrefix   // one key prefix ending in "/"
	KindPrefixes = domain.KindPrefixes // prefixes split by spaces
	KindWord     = domain.KindWord     // one word
	KindWords    = domain.KindWords    // words split by spaces
	KindDuration = domain.KindDuration // a Go duration or Nd
	KindPattern  = domain.KindPattern  // a Go regular expression
)

// Source words of a Resolved.
const (
	FromNote    = domain.FromNote
	FromDefault = domain.FromDefault
)

// MCPInstructions is the default of the text mcp-instructions, the rules of use the MCP server sends at initialize.
const MCPInstructions = domain.MCPInstructions

type (
	// Role is one row of the role table.
	Role = domain.Role
	// Var is a var a text accepts: {Name} or {Name:Source} in the text.
	Var = domain.Var
	// Text is one row of the text table.
	Text = domain.Text
	// Note is a stored note under Root, global scope.
	Note = domain.Note
	// Resolved is one role's answer: the value it reads and where it came from.
	Resolved = domain.Resolved
	// Roles is the resolved registry: every role of the table, every text with a note.
	Roles = domain.Roles
	// ResolveIn holds the notes under Root of the global scope.
	ResolveIn = domain.ResolveIn
	// ResolveOut is the registry and a line per note it could not use.
	ResolveOut = domain.ResolveOut
	// FillIn is a text and the values the caller has, by var name.
	FillIn = domain.FillIn
	// FillOut is the text with every var the caller had replaced, and the names of the vars it had not.
	FillOut = domain.FillOut
)

// RoleTable is every role, in the order docs/system.md lists them.
func RoleTable() []Role { return domain.RoleTable() }

// TextTable is every text.
func TextTable() []Text { return domain.TextTable() }

// RoleNamed is the table row of a role.
func RoleNamed(name string) (Role, bool) { return domain.RoleNamed(name) }

// TextNamed is the table row of a text.
func TextNamed(name string) (Text, bool) { return domain.TextNamed(name) }

// Resolve reads the notes into the registry (see domain.Resolve).
func Resolve(in ResolveIn) ResolveOut { return domain.Resolve(in) }

// Check says whether value is a value of role r.
func Check(r Role, value string) error { return domain.Check(r, value) }

// Defaults is the registry of a store with no note: every role at its general default, no text note.
func Defaults() Roles { return domain.Defaults() }

// Fill replaces each {name} and {name:source} whose name is in Vars by its value (see domain.Fill).
func Fill(in FillIn) FillOut { return domain.Fill(in) }
