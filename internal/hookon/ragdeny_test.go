// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
)

// intent is pretool's only; deny yes|no is a pretool rag's only (docs/hooks.md, "rag at pretool, deny, intent").
func TestParseReadsIntentAndDenyRag(t *testing.T) {
	for _, c := range []struct {
		name  string
		pairs []string
		bad   []string
	}{
		{"intent on pretool", []string{"hook/on/pretool/r", "on", "hook/on/pretool/r/intent", "queue", "hook/on/pretool/r/action", "say x"}, nil},
		{"intent on posttool", []string{"hook/on/posttool/r", "on", "hook/on/posttool/r/intent", "queue", "hook/on/posttool/r/action", "say x"}, []string{"hook/on/posttool/r/intent"}},
		{"deny yes on a pretool rag", []string{"hook/on/pretool/r", "on", "hook/on/pretool/r/deny", "yes", "hook/on/pretool/r/action", "rag tool/"}, nil},
		{"deny on a posttool rag", []string{"hook/on/posttool/r", "on", "hook/on/posttool/r/deny", "yes", "hook/on/posttool/r/action", "rag tool/"}, []string{"hook/on/posttool/r/deny"}},
		{"deny on a pretool say", []string{"hook/on/pretool/r", "on", "hook/on/pretool/r/deny", "yes", "hook/on/pretool/r/action", "say x"}, []string{"hook/on/pretool/r/deny"}},
		{"deny maybe", []string{"hook/on/pretool/r", "on", "hook/on/pretool/r/deny", "maybe", "hook/on/pretool/r/action", "rag tool/"}, []string{"hook/on/pretool/r/deny"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: kvs(c.pairs...)})
			if !slices.Equal(got.Bad, c.bad) || (c.bad == nil) != (len(got.Notes) == 1) {
				t.Fatalf("notes %+v bad %v, want bad %v", got.Notes, got.Bad, c.bad)
			}
		})
	}
	n := notes(t, "hook/on/pretool/r", "on", "hook/on/pretool/r/deny", "yes", "hook/on/pretool/r/intent", "queue", "hook/on/pretool/r/action", "rag tool/")[0]
	if !n.DenyRag || n.Intent == nil || !n.Intent.MatchString("a Queue") {
		t.Fatalf("%+v", n)
	}
}

// bashCall is a Bash call's input with its description.
func bashCall(cmd, description string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": cmd, "description": description})
	return b
}

// intent reads the description, never the command; a call with no description, or of another tool, does not match.
func TestIntentMatchesTheDescriptionNotTheCommand(t *testing.T) {
	ns := notes(t, "hook/on/pretool/q", "on", "hook/on/pretool/q/intent", "queue", "hook/on/pretool/q/action", "say x")
	for _, c := range []struct {
		name, tool, cmd, description string
		hit                          bool
	}{
		{"the description holds it", "Bash", "python3 -c 'x'", "push an item to a queue", true},
		{"only the command holds it", "Bash", "echo queue", "print a word", false},
		{"no description", "Bash", "echo queue", "", false},
		{"another tool", "Read", "", "a queue file", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := Match(MatchIn{Event: "pretool", Tool: c.tool, Input: bashCall(c.cmd, c.description), Description: c.description, Session: "s1", Notes: ns})
			if (len(m.Hits) == 1) != c.hit {
				t.Fatalf("hits %+v, want hit %v", m.Hits, c.hit)
			}
		})
	}
}

// At pretool a Bash call's query is its description, a space, then its command (no description: the command alone); the
// counter's key text stays the command.
func TestPretoolQueryIsTheDescriptionThenTheCommand(t *testing.T) {
	ns := notes(t, "hook/on/pretool/r", "on", "hook/on/pretool/r/action", "rag tool/")
	cmd := "python3 -c 'import q'"
	m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bashCall(cmd, "push an item to a kv queue"), Description: "push an item to a kv queue", Session: "s1", Notes: ns})
	if len(m.Hits) != 1 || m.Hits[0].Query != Similar("push an item to a kv queue "+cmd) || m.Hits[0].KeyText != cmd {
		t.Fatalf("%+v", m.Hits)
	}
	m = Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bashCall(cmd, ""), Session: "s1", Notes: ns})
	if len(m.Hits) != 1 || m.Hits[0].Query != Similar(cmd) {
		t.Fatalf("no description: %+v", m.Hits)
	}
}

// A pretool rag with deny yes refuses with the keys and their heads when a key passes; a recall after the last same call
// lifts it, silent; with no key passing it neither refuses nor says.
func TestActDenyRagRefusesWithTheKeysAndTheirHeads(t *testing.T) {
	ns := notes(t, "hook/on/pretool/toolrag", "on", "hook/on/pretool/toolrag/deny", "yes", "hook/on/pretool/toolrag/minscore", "0.25",
		"hook/on/pretool/toolrag/action", "rag tool/")
	cmd := "python3 -c 'import q'"
	m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bashCall(cmd, "push an item"), Description: "push an item", Session: "s1", Notes: ns})
	found := map[string][]Found{"toolrag": {{Key: "tool/kvq-cli", Score: 0.5, Head: "chatlog q push PREFIX: a kv prefix as a queue\nmore lines"}, {Key: "tool/low", Score: 0.1, Head: "x"}}}
	in := ActIn{Hits: m.Hits, Found: found, HasTurn: true, ToolUseID: "this"}
	got := Act(in)
	want := "chatlog hook/on/pretool/toolrag: a tool for this exists: tool/kvq-cli: chatlog q push PREFIX: a kv prefix as a queue: use it, or read a key named (kv_read) and run the call again"
	if got.Deny != want || got.Context != "" || !reflect.DeepEqual(got.Fired, []Fired{fired("pretool", "toolrag", "deny", sha16(cmd), 0)}) || got.Found["toolrag"] != 1 {
		t.Fatalf("deny %q context %q fired %+v found %v", got.Deny, got.Context, got.Fired, got.Found)
	}
	in.Turn = know.Turn{Uses: []know.Use{use("mcp__chatlog__kv_read", `{"keys":["tool/kvq-cli"]}`)}}
	if got := Act(in); got.Deny != "" || got.Context != "" || len(got.Fired) != 0 {
		t.Fatalf("after a recall: %+v", got)
	}
	in.Turn, in.Found = know.Turn{}, map[string][]Found{"toolrag": {{Key: "tool/low", Score: 0.1}}}
	if got := Act(in); got.Deny != "" || got.Context != "" || !reflect.DeepEqual(got.Fired, []Fired{fired("pretool", "toolrag", "rag", sha16(cmd), 0)}) {
		t.Fatalf("no key passes: %+v", got)
	}
}
