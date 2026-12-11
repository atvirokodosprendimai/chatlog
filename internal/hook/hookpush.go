// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

// pushIn is one event as a push note queues it (docs/hooks.md, "push PREFIX"): the hook's clock, the call, its error
// (Failed) or result (posttool), or the classifier's reason (Denied), the session and the call's id, and the note's
// prefix.
type pushIn struct {
	Now                        time.Time
	Tool                       string
	Failed                     bool
	Result                     string
	Denied                     bool
	Reason                     string
	Input                      json.RawMessage
	Session, ToolUseID, Prefix string
}

// pushOut is one queue item: the list it goes to (PREFIX/<session8>), its one-line head and its body.
type pushOut struct{ Prefix, Item, Body string }

// The cuts of a pushed call: enough to know what happened and to which call; the whole call is in its tool row and the
// transcript, found by tool_use_id.
const (
	pushResultMax = 300
	pushRuleMax   = 100
	pushInputMax  = 120
)

// pushItem builds the item a push note queues. Each field is made one line, then redacted and cut (Field: a secret is
// never stored half); the head carries no " | " (kvq keeps it to separate an item from its state) and fits kvq.ItemMax.
func pushItem(in pushIn) pushOut {
	at := in.Now.UTC()
	if touchesEnv(in.Input) {
		in.Result = redact.DotenvOutput // as the call's tool row (outputField): a result or an error may quote the dotenv values
	}
	head := in.Tool + " at " + at.Format("15:04:05Z")
	var lines []string // the body lines between tool and input
	switch {
	case in.Denied:
		rule, reason := denial(in.Reason)
		if touchesEnv(in.Input) {
			reason = redact.DotenvOutput // as the denied call's row: a reason may quote the dotenv values
		}
		rule, reason = Field(oneLine(rule), pushRuleMax), Field(oneLine(reason), pushResultMax)
		head = in.Tool + " denied at " + at.Format("15:04:05Z")
		if rule != "" {
			head += " [" + rule + "]"
			lines = append(lines, "rule: "+rule)
		}
		head += ": " + reason
		lines = append(lines, "reason: "+reason)
	case in.Failed:
		e := Field(oneLine(in.Result), pushResultMax)
		head = in.Tool + " failed at " + at.Format("15:04:05Z") + ": " + e
		lines = append(lines, "error: "+e)
	default:
		r := Field(oneLine(in.Result), pushResultMax)
		head += ": " + r
		lines = append(lines, "result: "+r)
	}
	item := oneLine(head)
	for strings.Contains(item, " | ") { // one pass leaves one in a run ("a | | b"); each pass takes a "|" away, so it ends
		item = strings.ReplaceAll(item, " | ", " / ")
	}
	item = tei.Clip(item, kvq.ItemMax)
	body := append([]string{"time: " + at.Format(time.RFC3339), "tool: " + oneLine(in.Tool)}, lines...)
	body = append(body, "input: "+pushInput(in.Tool, in.Input), "session: "+in.Session)
	if in.ToolUseID != "" {
		body = append(body, "tool_use_id: "+in.ToolUseID)
	}
	return pushOut{Prefix: in.Prefix + "/" + in.Session[:min(len(in.Session), 8)], Item: item, Body: strings.Join(body, "\n")}
}

// denial splits a classifier's reason into the rule in its leading brackets and the rest; a reason that does not open
// with "[" or never closes it has no rule and is all reason.
func denial(reason string) (rule, rest string) {
	if strings.HasPrefix(reason, "[") {
		if i := strings.Index(reason, "]"); i > 0 {
			return reason[1:i], strings.TrimSpace(reason[i+1:])
		}
	}
	return "", reason
}

// pushInput is the call as a push keeps it: the text the notes match (the command for Bash, else the input's JSON),
// one line, cut to pushInputMax; a call that names a dotenv file keeps only the file names, as the tool row does.
func pushInput(tool string, input json.RawMessage) string {
	text := know.ToolText(tool, input)
	if touchesEnv(input) {
		text = envNames(input)
	}
	return Field(oneLine(text), pushInputMax)
}

// oneLine makes every whitespace run, newlines among them, one space, and trims the ends.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// pushNote queues one push hit's item through kvq's push: the store's one kv writer, and the push event to the events
// file when the hook has one. What fails is returned for the log; the call passes.
func (d Deps) pushNote(ctx context.Context, in Input, m hookon.MatchIn, project string, h hookon.Hit) error {
	out := pushItem(pushIn{Now: d.Now(), Tool: in.ToolName, Failed: m.Failed, Result: m.Result,
		Denied: in.Event == "PermissionDenied", Reason: in.Reason, Input: in.ToolInput,
		Session: in.SessionID, ToolUseID: in.ToolUseID, Prefix: h.Note.Text})
	q := kvq.Queue{Store: d.Store, Now: d.Now}
	if d.EventsPath != "" {
		q.Notify = &kvq.FileNotifier{Path: d.EventsPath} // set only here: a nil *FileNotifier in the interface would not read as none
	}
	a, err := q.Do(ctx, kvq.Request{Op: "push", Project: project, Prefix: out.Prefix, Item: out.Item, Body: out.Body})
	if err != nil {
		return fmt.Errorf("hook notes: push %s: item not pushed, the call passes: %w", h.Note.Name, err)
	}
	// the size warnings are dropped on purpose: kvq's item cap (300) is above the store's soft length (200), so most
	// failures would log one; the item is stored all the same. Only a push event that was not sent is worth the log.
	for _, w := range a.Warnings {
		if strings.HasPrefix(w, "pushed, but") {
			return fmt.Errorf("hook notes: push %s: %s %s", h.Note.Name, a.Key, w)
		}
	}
	return nil
}
