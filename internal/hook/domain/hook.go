// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the hook handler: over plain values it builds the texts a hook prints and stores
// (the prompt's clock, the PostToolUse time line, the JSON the hook answers with), cuts and scans the JSON of a tool
// call, decides which transcript is the actor's, how a push note's item reads, which owed texts are fresh, what the
// knowledge cursor holds and how a mode word reads. It reads no store, file, clock or environment; internal/hook is the
// shell that reads them and maps what it read into these In values.
package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Clip returns s within n bytes, on a rune boundary.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// OneLine makes every whitespace run, newlines among them, one space, and trims the ends.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// CutIn is a text (already redacted by the caller) and the most bytes it may keep.
type CutIn struct {
	Text string
	Max  int
}

// CutOut is the text within Max bytes on a rune boundary, with a marker saying how much was left out.
type CutOut struct{ Text string }

// Cut caps a stored text at Max bytes on a rune boundary, with a marker saying how much was left out.
func Cut(in CutIn) CutOut {
	if len(in.Text) <= in.Max {
		return CutOut{Text: in.Text}
	}
	kept := Clip(in.Text, in.Max)
	return CutOut{Text: kept + fmt.Sprintf("…[+%d bytes]", len(in.Text)-len(kept))}
}

// ClockIn is the hook's time, the location to show it in, and the session's previous prompt time when it has one.
type ClockIn struct {
	Now     time.Time
	Loc     *time.Location
	Prev    time.Time
	HasPrev bool
}

// ClockOut is the prompt's timestamp.
type ClockOut struct{ Text string }

// Clock is the prompt's timestamp: UTC, the local time with its zone, and the time since the session's previous prompt.
func Clock(in ClockIn) ClockOut {
	s := fmt.Sprintf("now %s UTC | %s %s", in.Now.UTC().Format(time.RFC3339), in.Now.In(in.Loc).Format("2006-01-02T15:04:05-07:00"), zone(in.Now, in.Loc))
	if in.HasPrev {
		return ClockOut{Text: s + " | previous prompt " + age(in.Now.Sub(in.Prev)) + " ago"}
	}
	return ClockOut{Text: s + " | first prompt of this session"}
}

// zone names a location for a reader: its IANA name when it has one, else its abbreviation.
func zone(t time.Time, loc *time.Location) string {
	if n := loc.String(); n != "Local" && n != "" {
		return n
	}
	abbr, _ := t.In(loc).Zone()
	return abbr
}

// age rounds a duration to what a person reads: seconds under an hour, minutes above.
func age(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Hour {
		return d.Round(time.Second).String()
	}
	return d.Round(time.Minute).String()
}

// PostTimeIn is the hook's time, the location to show it in, and when the call started when its row was open.
type PostTimeIn struct {
	Now     time.Time
	Loc     *time.Location
	Start   time.Time
	Started bool
}

// PostTimeOut is the time line a PostToolUse prints.
type PostTimeOut struct{ Text string }

// PostTime is the PostToolUse time line: now in UTC, and when the call started and how long it took when known.
func PostTime(in PostTimeIn) PostTimeOut {
	text := "now " + in.Now.UTC().Format(time.RFC3339) + " UTC"
	if in.Started {
		text += fmt.Sprintf(" | call started %s %s, took %.3f s", in.Start.In(in.Loc).Format("15:04:05"), zone(in.Start, in.Loc), in.Now.Sub(in.Start).Seconds())
	}
	return PostTimeOut{Text: text}
}

// RenderIn is what one event answers: the event's name, a Stop gate's block reason, a PreToolUse refusal and the context.
type RenderIn struct{ Event, Block, Deny, Context string }

// RenderOut is the JSON Claude Code reads, one line; nil when the event answers nothing.
type RenderOut struct{ Out []byte }

// Render is the JSON a hook prints for an answer: a block, a refusal (with the context when there is one), or the
// context alone; nothing when there is none of them.
func Render(in RenderIn) (RenderOut, error) {
	var out any
	switch {
	case in.Block != "":
		out = map[string]string{"decision": "block", "reason": in.Block}
	case in.Deny != "":
		h := map[string]string{"hookEventName": in.Event, "permissionDecision": "deny", "permissionDecisionReason": in.Deny}
		if in.Context != "" {
			h["additionalContext"] = in.Context
		}
		out = map[string]any{"hookSpecificOutput": h}
	case in.Context != "":
		out = map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": in.Event, "additionalContext": in.Context}}
	}
	if out == nil {
		return RenderOut{}, nil
	}
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(out); err != nil {
		return RenderOut{}, err
	}
	return RenderOut{Out: b.Bytes()}, nil
}

// TextIn is a JSON value as the hook received it.
type TextIn struct{ Raw json.RawMessage }

// TextOut is the value as a person reads it.
type TextOut struct{ Text string }

// Text is a JSON value as a person reads it: a string's own text, anything else compact JSON; "" for nothing.
func Text(in TextIn) TextOut {
	if len(in.Raw) == 0 {
		return TextOut{}
	}
	var s string
	if json.Unmarshal(in.Raw, &s) == nil {
		return TextOut{Text: s}
	}
	var b bytes.Buffer
	if err := json.Compact(&b, in.Raw); err != nil {
		return TextOut{Text: string(in.Raw)}
	}
	return TextOut{Text: b.String()}
}

// StringsIn is a JSON value (a tool's input).
type StringsIn struct{ Raw json.RawMessage }

// StringsOut is every string in the value, objects walked in key order; none when the value is not JSON.
type StringsOut struct{ Strings []string }

// Strings lists every string in a JSON value, depth first, object keys in order.
func Strings(in StringsIn) StringsOut {
	var v any
	if json.Unmarshal(in.Raw, &v) != nil {
		return StringsOut{}
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(x)) {
				walk(x[k])
			}
		}
	}
	walk(v)
	return StringsOut{Strings: out}
}

// DeniedIn is the mark a denied call's row opens with and the classifier's reason ("" none).
type DeniedIn struct{ Mark, Reason string }

// DeniedOut is the text of a denied call's row.
type DeniedOut struct{ Text string }

// Denied is the output a PermissionDenied row stores: the mark, the reason after it when there is one, closed by "]".
func Denied(in DeniedIn) DeniedOut {
	if in.Reason != "" {
		return DeniedOut{Text: in.Mark + ": " + in.Reason + "]"}
	}
	return DeniedOut{Text: in.Mark + "]"}
}

// RefusedIn is the mark a refused call's row opens with and the gate's refusal text.
type RefusedIn struct{ Mark, Deny string }

// RefusedOut is the text of a refused call's row.
type RefusedOut struct{ Text string }

// Refused is the output a refused call's row stores: the mark and the refusal's text up to its first ":", closed by "]".
func Refused(in RefusedIn) RefusedOut {
	head, _, _ := strings.Cut(in.Deny, ":")
	return RefusedOut{Text: in.Mark + head + "]"}
}

// OwedScrubIn is an owed text, the call's tool text, the dotenv file names of the call and whether it touches one.
type OwedScrubIn struct {
	Owed, ToolText, Names string
	TouchesEnv            bool
}

// OwedScrubOut is the owed text with the call's command replaced by the file names when the call touches a dotenv file.
type OwedScrubOut struct{ Text string }

// OwedScrub keeps a stored owed text free of a dotenv call's command: a say's {key} (the command, cut as {key} expands
// it) names a dotenv file, so the command in it becomes the file names, as the call's own row does.
func OwedScrub(in OwedScrubIn) OwedScrubOut {
	kt := Clip(OneLine(in.ToolText), 200)
	if kt != "" && in.TouchesEnv {
		return OwedScrubOut{Text: strings.ReplaceAll(in.Owed, kt, in.Names)}
	}
	return OwedScrubOut{Text: in.Owed}
}
