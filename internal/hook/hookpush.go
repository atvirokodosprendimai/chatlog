// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/redact"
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
type pushOut = domain.PushOut

// pushItem builds the item a push note queues: the pure T in internal/hook/domain over the call's values, with this
// package's redact-then-cut (Field) and the queue's item cap handed in.
func pushItem(in pushIn) pushOut {
	return domain.Push(domain.PushIn{Now: in.Now, Tool: in.Tool, Failed: in.Failed, Result: in.Result, Denied: in.Denied, Reason: in.Reason,
		InputText: pushInput(in.Tool, in.Input), TouchesEnv: touchesEnv(in.Input), DotenvOutput: redact.DotenvOutput,
		Session: in.Session, ToolUseID: in.ToolUseID, Prefix: in.Prefix, ItemMax: kvq.ItemMax, Field: Field})
}

// pushInput is the call as a push keeps it: the text the notes match (the command for Bash, else the input's JSON),
// one line, cut to domain.PushInputMax; a call that names a dotenv file keeps only the file names, as the tool row does.
func pushInput(tool string, input json.RawMessage) string {
	text := know.ToolText(tool, input)
	if touchesEnv(input) {
		text = envNames(input)
	}
	return Field(domain.OneLine(text), domain.PushInputMax)
}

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
