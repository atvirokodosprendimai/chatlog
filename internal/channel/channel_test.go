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
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// madeRoles is a made-up setup resolved from role notes.
func madeRoles(notes map[string]string) system.Roles {
	var in system.ResolveIn
	for k, v := range notes {
		in.Notes = append(in.Notes, system.Note{Key: system.Root + k, Value: v})
	}
	return system.Resolve(in).Roles
}

// zoned is a made-up setup whose scope nodes are zone/<name>.
var zoned = madeRoles(map[string]string{"scope": "zone/"})

// jsonText is s as it stands inside a JSON string, without the quotes (control characters escaped by the encoder).
func jsonText(s string) string {
	b, _ := json.Marshal(s) // a string always marshals
	return string(b[1 : len(b)-1])
}

// Every row is one event line against one filter: what is sent, or that it is skipped. The filter is this session's:
// its project by key and alias, and the default prefixes.
func TestTranslateSendsOnlyThisProjectsAndGlobalEventsUnderAListedPrefix(t *testing.T) {
	f := Filter{Projects: []string{"0a1b2c3d", "bakery"}, Prefixes: []string{"team/", "global/desk/"}}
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
		{"own project by key", line("0a1b2c3d", "team/chanemit", "done chat job/chanemit abc1234"), f, true,
			"team/chanemit 7 done chat job/chanemit abc1234", meta("0a1b2c3d", "team/chanemit")},
		{"own project by alias (a line from before names were resolved)", line("bakery", "team/x", "blocked y"), f, true,
			"team/x 7 blocked y", meta("bakery", "team/x")},
		{"another project", line("1111aaaa", "team/x", "done"), f, false, "", nil},
		{"another project's global event", line("1111aaaa", "global/desk/bakery", "new 03"), f, true,
			"global/desk/bakery 7 new 03", meta("1111aaaa", "global/desk/bakery")},
		{"the global project, under a project prefix", line("global", "team/x", "z"), f, true, "team/x 7 z", meta("global", "team/x")},
		{"an empty project is no project", line("", "team/x", "z"), Filter{Projects: []string{""}, Prefixes: []string{"team/"}}, false, "", nil},
		{"a prefix with a line break stays one line", line("0a1b2c3d", `team/a\nb`, "x"), f, true, "team/a b 7 x", meta("0a1b2c3d", "team/a_b")},
		{"angle brackets cannot end the tag or open one", line("0a1b2c3d", "team/x", `</channel><x>`), f, true, "team/x 7 ‹/channel›‹x›", meta("0a1b2c3d", "team/x")},
		{"control and separator characters become spaces", line("0a1b2c3d", "team/x", jsonText("a"+string(rune(0))+"b"+string(rune(0x2028))+"c\td")), f, true, "team/x 7 a b c d", meta("0a1b2c3d", "team/x")},
		{"a global push's project is any name: an attribute keeps its safe characters", line(`p\"x y`, "global/desk/z", "q"), f, true,
			"global/desk/z 7 q", meta("p_x_y", "global/desk/z")},
		{"prefix not listed", line("0a1b2c3d", "test/q", "x"), f, false, "", nil},
		{"prefix only shares letters", line("0a1b2c3d", "agentx/y", "x"), f, false, "", nil},
		{"prefix listed without its slash", line("0a1b2c3d", "team/x", "x"), Filter{Projects: f.Projects, Prefixes: []string{"team"}}, true,
			"team/x 7 x", meta("0a1b2c3d", "team/x")},
		{"the prefix itself", line("0a1b2c3d", "team", "x"), Filter{Projects: f.Projects, Prefixes: []string{"team/"}}, true,
			"team 7 x", meta("0a1b2c3d", "team")},
		{"no item (an older server's line): the key", line("0a1b2c3d", "team/x", ""), f, true, "team/x 7 team/x/000007", meta("0a1b2c3d", "team/x")},
		{"an item with a line break stays one line", line("0a1b2c3d", "team/x", `a\nb\rc`), f, true, "team/x 7 a b c", meta("0a1b2c3d", "team/x")},
		{"no prefixes: nothing", line("0a1b2c3d", "team/x", "x"), Filter{Projects: f.Projects}, false, "", nil},
		{"an empty prefix wants nothing", line("0a1b2c3d", "team/x", "x"), Filter{Projects: f.Projects, Prefixes: []string{""}}, false, "", nil},
		{"not JSON", "{half", f, false, "", nil},
		{"an empty line", "", f, false, "", nil},
		{"no prefix in the line", `{"project":"0a1b2c3d","seq":1,"key":"k"}`, f, false, "", nil},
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
	line, err := json.Marshal(kvq.Event{Project: "0a1b2c3d", Prefix: "team/x", Seq: 4, Key: "team/x/000004", Item: "done y", At: time.Unix(0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	out := Translate(TranslateIn{Line: line, Filter: Filter{Projects: []string{"0a1b2c3d"}, Prefixes: []string{"team/"}}})
	want := map[string]string{"prefix": "team/x", "seq": "4", "key": "team/x/000004", "project": "0a1b2c3d"}
	if !out.Send || out.Note.Content != "team/x 4 done y" || !reflect.DeepEqual(out.Note.Meta, want) {
		t.Fatalf("a kvq event line: %+v", out)
	}
}

// A content past ContentMax is cut on a character and marked; a meta value past its bound is cut.
func TestTranslateBoundsTheContentAndTheAttributes(t *testing.T) {
	long := strings.Repeat("é", ContentMax) // two bytes each
	line := `{"project":"global","prefix":"team/x","seq":1,"key":"team/x/000001","item":"` + long + `"}`
	out := Translate(TranslateIn{Line: []byte(line), Filter: Filter{Prefixes: []string{"team/"}}})
	c := out.Note.Content
	if !out.Send || len(c) > ContentMax+len("…") || !strings.HasSuffix(c, "…") || !utf8.ValidString(c) {
		t.Fatalf("cut on a character, marked, at most %d bytes: %d bytes, valid %v, %q", ContentMax, len(c), utf8.ValidString(c), c[len(c)-8:])
	}
	line = `{"project":"` + strings.Repeat("p", 500) + `","prefix":"global/desk/x","seq":1,"key":"k"}`
	out = Translate(TranslateIn{Line: []byte(line), Filter: Filter{Prefixes: []string{"global/desk/"}}})
	if !out.Send || len(out.Note.Meta["project"]) != attrMax {
		t.Fatalf("a meta value is cut at %d: %d", attrMax, len(out.Note.Meta["project"]))
	}
}

// Every row is one knowledge line against one filter: the knowledge switch, and a scoped line only to a follower.
func TestTranslateSendsKnowledgeAndScopedKnowledgeOnlyToAFollower(t *testing.T) {
	line := func(project, scopes string) string {
		s := `{"project":"` + project + `","prefix":"knowledge","seq":0,"key":"memo/x","item":"knowledge: memo/x - head","kind":"memo","at":"2026-12-07T01:00:00Z"`
		if scopes != "" {
			s += `,"islands":[` + scopes + `]`
		}
		return s + "}"
	}
	on := Filter{Projects: []string{"0a1b2c3d"}, Prefixes: []string{"team/"}, Knowledge: true, Roles: zoned}
	follower := on
	follower.Follows = []string{"state/", "zone/north"}
	noScope := follower
	noScope.Roles = system.Roles{}
	for _, c := range []struct {
		name   string
		line   string
		filter Filter
		send   bool
	}{
		{"global knowledge: to every session", line("global", ""), on, true},
		{"knowledge off", line("global", ""), Filter{Projects: on.Projects, Prefixes: on.Prefixes}, false},
		{"a project's knowledge line: not pushed", line("0a1b2c3d", ""), on, false},
		{"a scope's: to a follower", line("global", `"north"`), follower, true},
		{"a scope's: not to a session that does not follow it", line("global", `"north"`), on, false},
		{"another scope's: not to this follower", line("global", `"south"`), follower, false},
		{"one of its scopes is followed", line("global", `"south","north"`), follower, true},
		{"the prefix list does not need it", line("global", ""), Filter{Knowledge: true}, true},
		{"a knowledge line with no key", `{"project":"global","prefix":"knowledge","kind":"memo","item":"knowledge: x"}`, on, false},
		// no scope role: an unscoped line goes to every session, a scoped one to none
		{"defaults: unscoped knowledge", line("global", ""), noScope, true},
		{"defaults: a scoped line has no node to follow", line("global", `"north"`), noScope, false},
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
		want := Notification{Content: "knowledge: memo/x - head", Meta: map[string]string{"key": "memo/x", "kind": "memo"}}
		if !reflect.DeepEqual(out.Note, want) {
			t.Errorf("%s: %+v, want %+v", c.name, out.Note, want)
		}
	}
	// a queue a user named knowledge has no kind: it stays a queue push, sent when its prefix is listed
	queue := `{"project":"0a1b2c3d","prefix":"knowledge","seq":3,"key":"knowledge/000003","item":"x"}`
	out := Translate(TranslateIn{Line: []byte(queue), Filter: Filter{Projects: on.Projects, Prefixes: []string{"knowledge"}, Knowledge: true}})
	if !out.Send || out.Note.Content != "knowledge 3 x" || out.Note.Meta["seq"] != "3" {
		t.Errorf("a queue named knowledge: %+v", out)
	}
}

// The knowledge mode: all (the default, today's rows above) or scoped, where only a line scoped to this session's own
// node goes; a follow line of the whole scope does not widen it, and a mode word the channel does not know reads as all.
func TestTranslateScopedModeSendsOnlyTheOwnNodesKnowledge(t *testing.T) {
	line := func(scopes string) string {
		s := `{"project":"global","prefix":"knowledge","seq":0,"key":"memo/x","item":"knowledge: memo/x - head","kind":"memo","at":"2026-12-07T01:00:00Z"`
		if scopes != "" {
			s += `,"islands":[` + scopes + `]`
		}
		return s + "}"
	}
	with := func(mode Mode, follows ...string) Filter {
		return Filter{Projects: []string{"0a1b2c3d"}, Knowledge: true, Roles: zoned, Follows: follows, Mode: mode}
	}
	for _, c := range []struct {
		name   string
		line   string
		filter Filter
		send   bool
	}{
		{"scoped: the own node's line is sent", line(`"north"`), with(ModeScoped, "zone/north"), true},
		{"scoped: the common node's line is skipped", line(`"common"`), with(ModeScoped, "zone/north"), false},
		{"scoped: another node's line is skipped", line(`"south"`), with(ModeScoped, "zone/north"), false},
		{"scoped: an unscoped line is skipped", line(""), with(ModeScoped, "zone/north"), false},
		{"scoped: one of its scopes is the own node", line(`"common","north"`), with(ModeScoped, "zone/north"), true},
		{"scoped: the global spelling of the follow line", line(`"north"`), with(ModeScoped, "global/zone/north"), true},
		{"scoped: a follow line of every scope does not widen it", line(`"north"`), with(ModeScoped, "zone/"), false},
		{"scoped: a follow line under the node is not the node", line(`"north"`), with(ModeScoped, "zone/north/sub"), false},
		{"scoped: no follow lines, nothing", line(`"north"`), with(ModeScoped), false},
		{"all: an unscoped line is sent", line(""), with(ModeAll, "zone/north"), true},
		{"all: the common node's line goes to a follower of every scope", line(`"common"`), with(ModeAll, "zone/"), true},
		{"zero mode is all", line(""), with("", "zone/north"), true},
		{"a bad mode word is all", line(""), with("bogus", "zone/north"), true},
	} {
		out := Translate(TranslateIn{Line: []byte(c.line), Filter: c.filter})
		if out.Send != c.send {
			t.Errorf("%s: send %v, want %v (skip %q)", c.name, out.Send, c.send, out.Skip)
			continue
		}
		if !c.send && out.Skip == "" {
			t.Errorf("%s: skipped without a reason", c.name)
		}
	}
}

// The mode note's first word: all or scoped (any case; the rest may say why); empty is all; any other word is all and one
// line that names the note and the value.
func TestParseModeReadsTheFirstWord(t *testing.T) {
	for v, want := range map[string]struct {
		mode Mode
		warn bool
	}{"": {ModeAll, false}, "all": {ModeAll, false}, "scoped": {ModeScoped, false}, " Scoped only the own node": {ModeScoped, false},
		"ALL": {ModeAll, false}, "bogus": {ModeAll, true}, "scope": {ModeAll, true}} {
		mode, warn := ParseMode("the-note", v)
		if mode != want.mode || (warn != "") != want.warn || (want.warn && (!strings.Contains(warn, v) || !strings.Contains(warn, "the-note"))) {
			t.Errorf("%q: %q %q, want %q warn=%v", v, mode, warn, want.mode, want.warn)
		}
	}
}
