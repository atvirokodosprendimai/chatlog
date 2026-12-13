// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"time"
)

// The cuts of a pushed call: enough to know what happened and to which call; the whole call is in its tool row and the
// transcript, found by tool_use_id.
const (
	PushResultMax = 300
	PushRuleMax   = 100
	PushInputMax  = 120
)

// PushIn is one event as a push note queues it: the hook's time, the call, its error (Failed) or result, or the
// classifier's reason (Denied), the call as the push keeps it (InputText, already one line and cut), whether the call
// names a dotenv file (then no result or reason is kept, DotenvOutput stands for them), the session, the call's id,
// the note's prefix, the longest item the queue takes, and Field: the caller's redact-then-cut of one stored text.
type PushIn struct {
	Now          time.Time
	Tool         string
	Failed       bool
	Result       string
	Denied       bool
	Reason       string
	InputText    string
	TouchesEnv   bool
	DotenvOutput string
	Session      string
	ToolUseID    string
	Prefix       string
	ItemMax      int
	Field        func(s string, max int) string
}

// PushOut is one queue item: the list it goes to (PREFIX/<session8>), its one-line head and its body.
type PushOut struct{ Prefix, Item, Body string }

// Push builds the item a push note queues. Each field is made one line, then redacted and cut by Field (a secret is
// never stored half); the head carries no " | " (kvq keeps it to separate an item from its state) and fits ItemMax.
func Push(in PushIn) PushOut {
	at := in.Now.UTC()
	result := in.Result
	if in.TouchesEnv {
		result = in.DotenvOutput // as the call's tool row: a result or an error may quote the dotenv values
	}
	head := in.Tool + " at " + at.Format("15:04:05Z")
	var lines []string // the body lines between tool and input
	switch {
	case in.Denied:
		rule, reason := Denial(in.Reason)
		if in.TouchesEnv {
			reason = in.DotenvOutput // as the denied call's row: a reason may quote the dotenv values
		}
		rule, reason = in.Field(OneLine(rule), PushRuleMax), in.Field(OneLine(reason), PushResultMax)
		head = in.Tool + " denied at " + at.Format("15:04:05Z")
		if rule != "" {
			head += " [" + rule + "]"
			lines = append(lines, "rule: "+rule)
		}
		head += ": " + reason
		lines = append(lines, "reason: "+reason)
	case in.Failed:
		e := in.Field(OneLine(result), PushResultMax)
		head = in.Tool + " failed at " + at.Format("15:04:05Z") + ": " + e
		lines = append(lines, "error: "+e)
	default:
		r := in.Field(OneLine(result), PushResultMax)
		head += ": " + r
		lines = append(lines, "result: "+r)
	}
	item := OneLine(head)
	for strings.Contains(item, " | ") { // one pass leaves one in a run ("a | | b"); each pass takes a "|" away, so it ends
		item = strings.ReplaceAll(item, " | ", " / ")
	}
	item = Clip(item, in.ItemMax)
	body := append([]string{"time: " + at.Format(time.RFC3339), "tool: " + OneLine(in.Tool)}, lines...)
	body = append(body, "input: "+in.InputText, "session: "+in.Session)
	if in.ToolUseID != "" {
		body = append(body, "tool_use_id: "+in.ToolUseID)
	}
	return PushOut{Prefix: in.Prefix + "/" + in.Session[:min(len(in.Session), 8)], Item: item, Body: strings.Join(body, "\n")}
}

// Denial splits a classifier's reason into the rule in its leading brackets and the rest; a reason that does not open
// with "[" or never closes it has no rule and is all reason.
func Denial(reason string) (rule, rest string) {
	if strings.HasPrefix(reason, "[") {
		if i := strings.Index(reason, "]"); i > 0 {
			return reason[1:i], strings.TrimSpace(reason[i+1:])
		}
	}
	return "", reason
}
