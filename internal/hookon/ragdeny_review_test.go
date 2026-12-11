// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
)

// A deny rag never refuses the recall its own refusal asks for (a note cannot lock the session out), as a deny does not.
func TestADenyRagNeverRefusesTheRecallItAsksFor(t *testing.T) {
	ns := notes(t, "hook/on/pretool/r", "on", "hook/on/pretool/r/deny", "yes", "hook/on/pretool/r/action", "rag tool/")
	m := Match(MatchIn{Event: "pretool", Tool: "mcp__chatlog__kv_read", Input: json.RawMessage(`{"keys":["tool/kvq-cli"]}`), Session: "s1", Notes: ns})
	if len(m.Hits) != 0 {
		t.Fatalf("a recall matched a deny rag: %+v", m.Hits)
	}
}

// An intent deny rag is lifted only by a recall after the last same call: the look-back reads each earlier call's
// description, so a recall before a refused call of the same intent does not lift the next one.
func TestAnIntentDenyRagLiftsOnlyAfterTheLastSameCall(t *testing.T) {
	ns := notes(t, "hook/on/pretool/r", "on", "hook/on/pretool/r/deny", "yes", "hook/on/pretool/r/intent", "queue",
		"hook/on/pretool/r/minscore", "0.25", "hook/on/pretool/r/action", "rag tool/")
	cmd, desc := "python3 -c 'import q'", "push to a queue"
	call := bashCall(cmd, desc)
	m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: call, Description: desc, Session: "s1", Notes: ns})
	if len(m.Hits) != 1 {
		t.Fatalf("hits %+v", m.Hits)
	}
	in := ActIn{Hits: m.Hits, Found: map[string][]Found{"r": {{Key: "tool/kvq-cli", Score: 0.5, Head: "chatlog q push"}}}, HasTurn: true, ToolUseID: "this",
		Turn: know.Turn{Uses: []know.Use{use("mcp__chatlog__kv_read", `{"keys":["tool/x"]}`), {Name: "Bash", Input: call, ID: "t1"}}}}
	if got := Act(in); got.Deny == "" {
		t.Fatalf("a recall before the last same call lifted the deny: %+v", got)
	}
	in.Turn.Uses = append(in.Turn.Uses, use("mcp__chatlog__kv_read", `{"keys":["tool/kvq-cli"]}`))
	if got := Act(in); got.Deny != "" {
		t.Fatalf("a recall after the last same call did not lift: %+v", got)
	}
}
