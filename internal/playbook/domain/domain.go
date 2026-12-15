// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/playbook: over the two shelf prefixes it lays out the example notes of
// `chatlog seed`. It imports nothing; the roles reach it through internal/playbook/playbook.go.
//
// Intent: one neutral example set, each note saying it is an example. Invariants: no roles, store or clock here; the
// func takes one In by value and returns one Out. Promise: the same In gives the same Out.
package domain

// Note is one example note of `chatlog seed`.
type Note struct{ Key, Value string }

// ExamplesIn carries the two prefixes the example notes are laid out under.
type ExamplesIn struct{ Hooks, Situations string }

// ExamplesOut is the example notes in order.
type ExamplesOut struct{ Notes []Note }

// Examples is a small, neutral example set laid out under the roles only: one always-on line under the hooks prefix,
// one situation (its signature and its words) under the situations prefix, and one check rule. Each says it is an
// example to replace or delete; none names a shelf of the user's own notes.
func Examples(in ExamplesIn) ExamplesOut {
	hooks, sit := in.Hooks, in.Situations
	return ExamplesOut{Notes: []Note{
		{hooks + "prompt/01", "EXAMPLE of an always-on line: every key under " + hooks + "prompt/ is printed with each prompt; replace this value with your own rule, or del the key"},
		{sit + "ask-first", "EXAMPLE situation: a force push, a drop or an rm -rf | stop, say what it will touch, and wait for the user's word"},
		{sit + "ask-first/sig/1", `Bash :: git +push .*(--force|-f\b)|\brm +-rf\b|\bdrop +(table|database)\b`},
		{sit + "ask-first/words/1", `force.?push|\bdrop +(the +)?(table|database)\b|\brm +-rf\b`},
		{hooks + "check/rule/01", `Bash :: (^|[|;&]\s*)(cat|head|tail)\s+[^|;&]*\.(go|py|js|ts|md|ya?ml|json)\b :: a file was read through the shell: use the file-reading tool (an example rule; edit or del it)`},
	}}
}
