// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package transcript

import "github.com/atvirokodosprendimai/chatlog/internal/transcript/domain"

// The seen count (docs/hooks.md, "The seen count"): a message a hook or a gate writes to the model ends with
// " (×N this session)", N counted each time from the session's own transcript. The logic is in the pure T
// internal/transcript/domain; these keep the API.

// SeenHeadMax is the most of a text SeenHead keeps as a marker when the text has no ": " in it.
const SeenHeadMax = domain.SeenHeadMax

// SeenIn is a transcript's bytes (Claude Code's JSONL journal of the session) and the marker to count.
type SeenIn = domain.SeenIn

// SeenOut is how many entries hold the marker.
type SeenOut = domain.SeenOut

// CountSeen counts the transcript's entries that hold the marker and that the harness delivered to the model.
func CountSeen(in SeenIn) SeenOut { return domain.CountSeen(in) }

// SeenSuffix is the text appended to a message seen n times in this session, this one included: " (×n this session)".
func SeenSuffix(n int) string { return domain.SeenSuffix(domain.SeenSuffixIn{N: n}).Suffix }

// SeenLineIn is a message line, its marker and the session's transcript bytes (nil when it could not be read).
type SeenLineIn = domain.SeenLineIn

// Seen is the line with its seen count appended; an empty line stays empty.
func Seen(in SeenLineIn) string { return domain.Seen(in).Line }

// SeenHead is a message's marker by the one rule: the text up to its first ": " (the colon kept), else the whole text;
// at most SeenHeadMax bytes, cut at a rune's start.
func SeenHead(text string) string { return domain.SeenHead(domain.SeenHeadIn{Text: text}).Head }
