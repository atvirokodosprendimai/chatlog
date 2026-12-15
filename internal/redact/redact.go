// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package redact removes known secret shapes from text before it is stored or sent anywhere.
// It is best-effort: it knows shapes, not secrets, and a password said in plain prose passes.
// The logic is the pure T in internal/redact/domain; this package is its thin shell for callers.
package redact

import "github.com/atvirokodosprendimai/chatlog/internal/redact/domain"

// Marker replaces every secret value.
const Marker = domain.Marker

// DotenvOutput replaces the whole output of a tool call that touches a dotenv file: such a file is all values.
const DotenvOutput = domain.DotenvOutput

// DotenvCall replaces the input of a tool call that names dotenv files: only their names are kept, so the call stays
// findable by its file. One text for every source (hooks, Claude transcripts, Hermes sessions).
func DotenvCall(names []string) string { return domain.DotenvCall(names) }

// String returns s with every known secret shape replaced by Marker.
func String(s string) string { return domain.Redact(domain.RedactIn{Text: s}).Text }

// DotenvNames returns the dotenv file names s mentions; none for a text that names none.
func DotenvNames(s string) []string { return domain.Dotenv(domain.DotenvIn{Text: s}).Names }
