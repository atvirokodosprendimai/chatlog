// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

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
		return Filter{Projects: []string{"0a1b2c3d"}, Knowledge: true, Roles: zoned, Follows: follows, OwnFollows: follows, Mode: mode}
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
		{"scoped: the global layer's follow line alone is not the own node", line(`"north"`), Filter{Projects: []string{"0a1b2c3d"}, Knowledge: true, Roles: zoned, Follows: []string{"zone/north"}, Mode: ModeScoped}, false},
		{"scoped: a follow line with a trailing slash is the own node", line(`"north"`), with(ModeScoped, "zone/north/"), true},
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
		if !c.send && !strings.HasPrefix(out.Skip, "knowledge mode scoped:") {
			t.Errorf("%s: skip %q does not say the mode skipped it", c.name, out.Skip)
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
