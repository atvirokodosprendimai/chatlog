// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The seen count (docs/hooks.md, "The seen count"): a message a hook or a gate writes to the model ends with
// " (×N this session)", N counted each time from the session's own transcript, so the number stands next to the message.

// SeenHeadMax is the most of a text SeenHead keeps as a marker when the text has no ": " in it.
const SeenHeadMax = 120

// timesSign is U+00D7, the multiplication sign the owner wrote; a rune constant, so no typed escape is decoded on the way.
const timesSign rune = 0xd7

// SeenIn is a transcript's bytes (Claude Code's JSONL journal of the session) and the marker to count: a message's own
// fixed head.
type SeenIn struct {
	Transcript []byte
	Marker     string
}

// SeenOut is how many entries hold the marker.
type SeenOut struct {
	N int
}

// seenEntry is the part of an entry CountSeen reads to tell what the harness delivered from a copy or the model's words.
type seenEntry struct {
	Type       string `json:"type"`
	Attachment *struct {
		Type string `json:"type"`
	} `json:"attachment"`
}

// CountSeen counts the transcript's entries (one JSONL line each, a last line with no newline too) that hold the marker,
// as typed or as JSON writes it, and that the harness delivered to the model: a user or system entry (a deny lands as a
// tool_result, a block as a user text) or a hook's attachment (hook_additional_context and the other hook_ types) but not
// hook_success, which only echoes the hook's stdout. The model's own words (assistant), the api-request copies and every
// other type are not counted, so a message is counted once, not two or three times. A tool's result that quotes the
// message (a grep of the code that writes it) is a user entry too, and counts. An entry is counted once however often the
// marker occurs in it; a subagent's entry (isSidechain) counts like any other. An empty marker counts nothing; a line that
// is no JSON is skipped.
func CountSeen(in SeenIn) SeenOut {
	if in.Marker == "" {
		return SeenOut{}
	}
	raw, esc, html := []byte(in.Marker), jsonEscaped(in.Marker, false), jsonEscaped(in.Marker, true)
	n := 0
	for data := in.Transcript; len(data) > 0; {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			data = nil
		}
		if !bytes.Contains(line, raw) && !bytes.Contains(line, esc) && !bytes.Contains(line, html) {
			continue
		}
		var e seenEntry
		if json.Unmarshal(line, &e) != nil || !delivered(e) {
			continue
		}
		n++
	}
	return SeenOut{N: n}
}

// delivered says whether an entry is one the harness gave the model (CountSeen).
func delivered(e seenEntry) bool {
	switch e.Type {
	case "user", "system":
		return true
	case "attachment":
		return e.Attachment != nil && strings.HasPrefix(e.Attachment.Type, "hook_") && e.Attachment.Type != "hook_success"
	}
	return false
}

// jsonEscaped is s as it stands inside a JSON string, no quotes: HTML left as it is (as Claude Code writes it), or with
// <, > and & escaped (as a Go writer's json.Marshal does).
func jsonEscaped(s string, html bool) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(html)
	_ = enc.Encode(s) // a Go string always encodes
	out := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
	return bytes.TrimSuffix(bytes.TrimPrefix(out, []byte(`"`)), []byte(`"`))
}

// SeenSuffixIn is how many times a message was seen in this session, this one included.
type SeenSuffixIn struct{ N int }

// SeenSuffixOut is the text appended to the message.
type SeenSuffixOut struct{ Suffix string }

// SeenSuffix is the text appended to a message seen n times in this session, this one included: " (×n this session)".
func SeenSuffix(in SeenSuffixIn) SeenSuffixOut {
	return SeenSuffixOut{Suffix: " (" + string(timesSign) + strconv.Itoa(in.N) + " this session)"}
}

// SeenLineIn is a message line, its marker and the session's transcript bytes (nil when it could not be read).
type SeenLineIn struct {
	Line, Marker string
	Transcript   []byte
}

// SeenLineOut is the line with its seen count appended.
type SeenLineOut struct{ Line string }

// Seen is the line with its seen count appended: N = CountSeen + 1, since the line being written is not in the transcript
// yet (a transcript that lags the hook makes N one short at worst). An empty line stays empty: no message, no count.
func Seen(in SeenLineIn) SeenLineOut {
	if in.Line == "" {
		return SeenLineOut{}
	}
	n := CountSeen(SeenIn{Transcript: in.Transcript, Marker: in.Marker}).N + 1
	return SeenLineOut{Line: in.Line + SeenSuffix(SeenSuffixIn{N: n}).Suffix}
}

// SeenHeadIn is a message's text.
type SeenHeadIn struct{ Text string }

// SeenHeadOut is the message's marker.
type SeenHeadOut struct{ Head string }

// SeenHead is a message's marker by the one rule: the text up to its first ": " (the colon kept, the space not), else the
// whole text; at most SeenHeadMax bytes, cut at a rune's start.
func SeenHead(in SeenHeadIn) SeenHeadOut {
	text := in.Text
	if i := strings.Index(text, ": "); i >= 0 {
		text = text[:i+1]
	}
	if len(text) <= SeenHeadMax {
		return SeenHeadOut{Head: text}
	}
	n := SeenHeadMax
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return SeenHeadOut{Head: text[:n]}
}
