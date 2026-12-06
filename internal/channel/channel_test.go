// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
)

// Every row is one event line against one filter: what is sent, or that it is skipped. The filter is this session's:
// its project by key and alias, and the default prefixes.
func TestTranslateSendsOnlyThisProjectsAndGlobalEventsUnderAListedPrefix(t *testing.T) {
	f := Filter{Projects: []string{"095355b8", "teisoraos"}, Prefixes: []string{"agent/", "global/core/"}}
	line := func(project, prefix, item string) string {
		s := `{"project":"` + project + `","prefix":"` + prefix + `","seq":7,"key":"` + prefix + `/000007","at":"2026-12-06T21:00:00Z"`
		if item != "" {
			s += `,"item":"` + item + `"`
		}
		return s + "}"
	}
	meta := func(project, prefix string) map[string]string {
		return map[string]string{"prefix": prefix, "seq": "7", "key": prefix + "/000007", "project": project}
	}
	for _, c := range []struct {
		name    string
		line    string
		filter  Filter
		send    bool
		content string
		meta    map[string]string
	}{
		{"own project by key", line("095355b8", "agent/chanemit", "done chat task/chanemit abc1234"), f, true,
			"agent/chanemit 7 done chat task/chanemit abc1234", meta("095355b8", "agent/chanemit")},
		{"own project by alias (a line from before names were resolved)", line("teisoraos", "agent/x", "blocked y"), f, true,
			"agent/x 7 blocked y", meta("teisoraos", "agent/x")},
		{"another project", line("1111aaaa", "agent/x", "done"), f, false, "", nil},
		{"another project's global event", line("1111aaaa", "global/core/teisoraos", "new 03"), f, true,
			"global/core/teisoraos 7 new 03", meta("1111aaaa", "global/core/teisoraos")},
		{"the global project, under a project prefix", line("global", "agent/x", "z"), f, true, "agent/x 7 z", meta("global", "agent/x")},
		{"an empty project is no project", line("", "agent/x", "z"), Filter{Projects: []string{""}, Prefixes: []string{"agent/"}}, false, "", nil},
		{"a prefix with a line break stays one line", line("095355b8", `agent/a\nb`, "x"), f, true, "agent/a b 7 x", meta("095355b8", "agent/a\nb")},
		{"prefix not listed", line("095355b8", "test/q", "x"), f, false, "", nil},
		{"prefix only shares letters", line("095355b8", "agentx/y", "x"), f, false, "", nil},
		{"prefix listed without its slash", line("095355b8", "agent/x", "x"), Filter{Projects: f.Projects, Prefixes: []string{"agent"}}, true,
			"agent/x 7 x", meta("095355b8", "agent/x")},
		{"the prefix itself", line("095355b8", "agent", "x"), Filter{Projects: f.Projects, Prefixes: []string{"agent/"}}, true,
			"agent 7 x", meta("095355b8", "agent")},
		{"no item (an older server's line): the key", line("095355b8", "agent/x", ""), f, true, "agent/x 7 agent/x/000007", meta("095355b8", "agent/x")},
		{"an item with a line break stays one line", line("095355b8", "agent/x", `a\nb\rc`), f, true, "agent/x 7 a b c", meta("095355b8", "agent/x")},
		{"no prefixes: nothing", line("095355b8", "agent/x", "x"), Filter{Projects: f.Projects}, false, "", nil},
		{"an empty prefix wants nothing", line("095355b8", "agent/x", "x"), Filter{Projects: f.Projects, Prefixes: []string{""}}, false, "", nil},
		{"not JSON", "{half", f, false, "", nil},
		{"an empty line", "", f, false, "", nil},
		{"no prefix in the line", `{"project":"095355b8","seq":1,"key":"k"}`, f, false, "", nil},
	} {
		out := Translate(TranslateIn{Line: []byte(c.line), Filter: c.filter})
		if out.Send != c.send {
			t.Errorf("%s: send %v, want %v (skip %q)", c.name, out.Send, c.send, out.Skip)
			continue
		}
		if !c.send {
			if out.Skip == "" {
				t.Errorf("%s: skipped without a reason", c.name)
			}
			continue
		}
		if out.Note.Content != c.content || !reflect.DeepEqual(out.Note.Meta, c.meta) {
			t.Errorf("%s: got %q %v, want %q %v", c.name, out.Note.Content, out.Note.Meta, c.content, c.meta)
		}
	}
}

// The line Translate reads is the one kvq writes: a renamed JSON field there turns this red, not silent.
func TestTranslateReadsTheLineKvqWrites(t *testing.T) {
	line, err := json.Marshal(kvq.Event{Project: "095355b8", Prefix: "agent/x", Seq: 4, Key: "agent/x/000004", Item: "done y", At: time.Unix(0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	out := Translate(TranslateIn{Line: line, Filter: Filter{Projects: []string{"095355b8"}, Prefixes: []string{"agent/"}}})
	want := map[string]string{"prefix": "agent/x", "seq": "4", "key": "agent/x/000004", "project": "095355b8"}
	if !out.Send || out.Note.Content != "agent/x 4 done y" || !reflect.DeepEqual(out.Note.Meta, want) {
		t.Fatalf("a kvq event line: %+v", out)
	}
}
