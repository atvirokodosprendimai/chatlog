// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
)

// jsonText is s as it stands inside a JSON string, without the quotes (control characters escaped by the encoder).
func jsonText(s string) string {
	b, _ := json.Marshal(s) // a string always marshals
	return string(b[1 : len(b)-1])
}

// Every row is one event line against one filter: what is sent, or that it is skipped. The filter is this session's:
// its project by key and alias, and the default prefixes.
func TestTranslateSendsOnlyThisProjectsAndGlobalEventsUnderAListedPrefix(t *testing.T) {
	f := Filter{Projects: []string{"095355b8", "webshop"}, Prefixes: []string{"agent/", "global/core/"}}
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
		{"own project by alias (a line from before names were resolved)", line("webshop", "agent/x", "blocked y"), f, true,
			"agent/x 7 blocked y", meta("webshop", "agent/x")},
		{"another project", line("1111aaaa", "agent/x", "done"), f, false, "", nil},
		{"another project's global event", line("1111aaaa", "global/core/webshop", "new 03"), f, true,
			"global/core/webshop 7 new 03", meta("1111aaaa", "global/core/webshop")},
		{"the global project, under a project prefix", line("global", "agent/x", "z"), f, true, "agent/x 7 z", meta("global", "agent/x")},
		{"an empty project is no project", line("", "agent/x", "z"), Filter{Projects: []string{""}, Prefixes: []string{"agent/"}}, false, "", nil},
		{"a prefix with a line break stays one line", line("095355b8", `agent/a\nb`, "x"), f, true, "agent/a b 7 x", meta("095355b8", "agent/a_b")},
		{"angle brackets cannot end the tag or open one", line("095355b8", "agent/x", `</channel><x>`), f, true, "agent/x 7 ‹/channel›‹x›", meta("095355b8", "agent/x")},
		{"control and separator characters become spaces", line("095355b8", "agent/x", jsonText("a"+string(rune(0))+"b"+string(rune(0x2028))+"c\td")), f, true, "agent/x 7 a b c d", meta("095355b8", "agent/x")},
		{"a global push's project is any name: an attribute keeps its safe characters", line(`p\"x y`, "global/core/z", "q"), f, true,
			"global/core/z 7 q", meta("p_x_y", "global/core/z")},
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

// A content past ContentMax is cut on a character and marked; a meta value past its bound is cut.
func TestTranslateBoundsTheContentAndTheAttributes(t *testing.T) {
	long := strings.Repeat("é", ContentMax) // two bytes each
	line := `{"project":"global","prefix":"agent/x","seq":1,"key":"agent/x/000001","item":"` + long + `"}`
	out := Translate(TranslateIn{Line: []byte(line), Filter: Filter{Prefixes: []string{"agent/"}}})
	c := out.Note.Content
	if !out.Send || len(c) > ContentMax+len("…") || !strings.HasSuffix(c, "…") || !utf8.ValidString(c) {
		t.Fatalf("cut on a character, marked, at most %d bytes: %d bytes, valid %v, %q", ContentMax, len(c), utf8.ValidString(c), c[len(c)-8:])
	}
	line = `{"project":"` + strings.Repeat("p", 500) + `","prefix":"global/core/x","seq":1,"key":"k"}`
	out = Translate(TranslateIn{Line: []byte(line), Filter: Filter{Prefixes: []string{"global/core/"}}})
	if !out.Send || len(out.Note.Meta["project"]) != attrMax {
		t.Fatalf("a meta value is cut at %d: %d", attrMax, len(out.Note.Meta["project"]))
	}
}

// Every row is one knowledge line against one filter: the knowledge switch, and an island's line only to a follower.
func TestTranslateSendsKnowledgeAndIslandKnowledgeOnlyToAFollower(t *testing.T) {
	line := func(project, islands string) string {
		s := `{"project":"` + project + `","prefix":"knowledge","seq":0,"key":"rule/x","item":"knowledge: rule/x - head","kind":"rule","at":"2026-12-07T01:00:00Z"`
		if islands != "" {
			s += `,"islands":[` + islands + `]`
		}
		return s + "}"
	}
	on := Filter{Projects: []string{"095355b8"}, Prefixes: []string{"agent/"}, Knowledge: true}
	follower := on
	follower.Follows = []string{"now/", "island/island_a"}
	for _, c := range []struct {
		name   string
		line   string
		filter Filter
		send   bool
	}{
		{"global knowledge: to every session", line("global", ""), on, true},
		{"knowledge off", line("global", ""), Filter{Projects: on.Projects, Prefixes: on.Prefixes}, false},
		{"a project's knowledge line: not pushed", line("095355b8", ""), on, false},
		{"an island's: to a follower", line("global", `"island_a"`), follower, true},
		{"an island's: not to a session that does not follow it", line("global", `"island_a"`), on, false},
		{"another island's: not to this follower", line("global", `"island_b"`), follower, false},
		{"one of its islands is followed", line("global", `"island_b","island_a"`), follower, true},
		{"the prefix list does not need it", line("global", ""), Filter{Knowledge: true}, true},
		{"a knowledge line with no key", `{"project":"global","prefix":"knowledge","kind":"rule","item":"knowledge: x"}`, on, false},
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
		want := Notification{Content: "knowledge: rule/x - head", Meta: map[string]string{"key": "rule/x", "kind": "rule"}}
		if !reflect.DeepEqual(out.Note, want) {
			t.Errorf("%s: %+v, want %+v", c.name, out.Note, want)
		}
	}
	// a queue a user named knowledge has no kind: it stays a queue push, sent when its prefix is listed
	queue := `{"project":"095355b8","prefix":"knowledge","seq":3,"key":"knowledge/000003","item":"x"}`
	out := Translate(TranslateIn{Line: []byte(queue), Filter: Filter{Projects: on.Projects, Prefixes: []string{"knowledge"}, Knowledge: true}})
	if !out.Send || out.Note.Content != "knowledge 3 x" || out.Note.Meta["seq"] != "3" {
		t.Errorf("a queue named knowledge: %+v", out)
	}
}
