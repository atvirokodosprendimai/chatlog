// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func use(name, input string) Use { return Use{Name: name, Input: json.RawMessage(input)} }

func bash(cmd string) Use {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return Use{Name: "Bash", Input: b}
}

func checkNotes() []Note {
	return notes(
		"hook/check/skip/1", "nightly tick",
		"hook/check/change/1", `git +push|deploy\.sh`,
		"hook/check/bare", "Status, na?",
		"hook/check/rule/1", `Bash :: (^|[|;&]\s*)(cat|head|sed -n)\s+\S+\.(go|md) :: file read through the shell`,
		"hook/check/rule/2", `Edit :: \.lock :: a lock file edited by hand`,
	)
}

func TestParseRules(t *testing.T) {
	type flat struct {
		Skip, Bare, Users, Bad []string
		Change                 int
	}
	for _, c := range []struct {
		name string
		in   ParseRulesIn
		want flat
	}{
		{"every kind of note", ParseRulesIn{"hook/check/", checkNotes()},
			flat{Skip: []string{"nightly tick"}, Bare: []string{"status", "na"}, Users: []string{"file read through the shell", "a lock file edited by hand"}, Change: 1}},
		{"bad notes are named, a message may hold colons", ParseRulesIn{"hook/check/", notes(
			"hook/check/rule/1", "Bash :: only two parts",
			"hook/check/rule/2", `Bash :: (?=x) :: lookahead`,
			"hook/check/rule/3", "Bash :: x :: ",
			"hook/check/change/1", `(`,
			"hook/check/rule/4", "Bash :: x :: fine :: with :: colons")},
			flat{Users: []string{"fine :: with :: colons"}, Bad: []string{"hook/check/rule/1", "hook/check/rule/2", "hook/check/rule/3", "hook/check/change/1"}}},
		{"another check prefix reads only its own", ParseRulesIn{"hk/check/", notes("hk/check/skip/1", "tick-a", "hook/check/skip/1", "tick-b")}, flat{Skip: []string{"tick-a"}}},
		{"a rule key with a slash is not a rule", ParseRulesIn{"hook/check/", notes("hook/check/rule/1/x", "Bash :: x :: y")}, flat{}},
		{"no notes", ParseRulesIn{Check: "hook/check/"}, flat{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := ParseRules(c.in)
			got := flat{Skip: out.Rules.Skip, Bare: out.Rules.Bare, Bad: out.Bad, Change: len(out.Rules.Change)}
			for _, u := range out.Rules.User {
				got.Users = append(got.Users, u.Msg)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestShort(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ShortIn
		want ShortOut
	}{
		{"one word", ShortIn{"why?"}, ShortOut{true}},
		{"six words", ShortIn{"one two three four five six"}, ShortOut{true}},
		{"seven words", ShortIn{"one two three four five six seven"}, ShortOut{false}},
		{"a smile makes a long prompt short", ShortIn{"please look at the failing build and tell me why ;)"}, ShortOut{true}},
		{"another smile", ShortIn{"please look at the failing build and tell me why :D"}, ShortOut{true}},
		{"empty", ShortIn{}, ShortOut{true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Short(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestSkipped(t *testing.T) {
	rules := Rules{Skip: []string{"nightly tick", ""}}
	for _, c := range []struct {
		name string
		in   SkippedIn
		want SkippedOut
	}{
		{"a harness reminder", SkippedIn{rules, "<system-reminder> x"}, SkippedOut{true}},
		{"a task notification, spaces around", SkippedIn{rules, "  <task-notification>x"}, SkippedOut{true}},
		{"a prefix from the notes", SkippedIn{rules, "nightly tick 12"}, SkippedOut{true}},
		{"a harness tag later in the prompt is not a skip", SkippedIn{rules, "see <system-reminder> then edit"}, SkippedOut{false}},
		{"an empty skip note skips nothing", SkippedIn{rules, "anything"}, SkippedOut{false}},
		{"no rules", SkippedIn{Prompt: "nightly tick 12"}, SkippedOut{false}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Skipped(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
			if got := c.in.Rules.Skipped(c.in.Prompt); got != c.want.Skipped {
				t.Errorf("the method says %v, the func %v", got, c.want.Skipped)
			}
		})
	}
}

func TestAudit(t *testing.T) {
	rules := ParseRules(ParseRulesIn{"hook/check/", checkNotes()}).Rules
	long := "please look at the failing build and tell me why it broke"
	for _, c := range []struct {
		name string
		in   AuditIn
		want AuditOut
	}{
		{"an edit with no kv_write", AuditIn{Turn{long, []Use{use("Edit", `{}`)}}, rules}, AuditOut{Unwritten: "Edit x1"}},
		{"the same with a kv_write", AuditIn{Turn{long, []Use{use("Edit", `{}`), use("mcp__chatlog__kv_write", `{}`)}}, rules}, AuditOut{}},
		{"two edits and a write, sorted", AuditIn{Turn{long, []Use{use("Edit", `{}`), use("Write", `{}`), use("Edit", `{}`)}}, Rules{}}, AuditOut{Unwritten: "Edit x2, Write x1"}},
		{"a cron tool is a change", AuditIn{Turn{long, []Use{use("CronCreate", `{}`), use("CronDelete", `{}`)}}, rules}, AuditOut{Unwritten: "CronCreate x1, CronDelete x1"}},
		{"a shell command is a change only when a note says so", AuditIn{Turn{long, []Use{bash("ls"), bash("git push origin x")}}, rules}, AuditOut{Unwritten: "Bash x1"}},
		{"a plain shell command is not", AuditIn{Turn{long, []Use{bash("ls")}}, rules}, AuditOut{}},
		{"a short prompt with tools and no recall", AuditIn{Turn{"why?", []Use{bash("ls")}}, rules}, AuditOut{Unrecalled: true}},
		{"a smile makes a long prompt short", AuditIn{Turn{long + " ;)", []Use{bash("ls")}}, rules}, AuditOut{Unrecalled: true}},
		{"a short prompt with a recall", AuditIn{Turn{"why?", []Use{use("mcp__chatlog__chat_search", `{}`), bash("ls")}}, rules}, AuditOut{}},
		{"kv_read counts as a recall", AuditIn{Turn{"why?", []Use{use("mcp__chatlog__kv_read", `{}`), bash("ls")}}, rules}, AuditOut{}},
		{"a short prompt answered without tools", AuditIn{Turn{"why?", nil}, rules}, AuditOut{}},
		{"a bare built-in answer", AuditIn{Turn{"OK.", []Use{bash("ls")}}, rules}, AuditOut{}},
		{"a bare answer from the note", AuditIn{Turn{"Status!", []Use{bash("ls")}}, rules}, AuditOut{}},
		{"six words is still short", AuditIn{Turn{"one two three four five six", []Use{bash("ls")}}, rules}, AuditOut{Unrecalled: true}},
		{"a harness tag later in the prompt is not a skip", AuditIn{Turn{"see <system-reminder> then edit", []Use{bash("ls")}}, rules}, AuditOut{Unrecalled: true}},
		{"seven words is not short", AuditIn{Turn{"one two three four five six seven", []Use{bash("ls")}}, rules}, AuditOut{}},
		{"harness prompts are not audited", AuditIn{Turn{"<system-reminder> x", []Use{use("Edit", `{}`)}}, rules}, AuditOut{}},
		{"task notifications neither", AuditIn{Turn{"<task-notification>x", []Use{use("Edit", `{}`)}}, rules}, AuditOut{}},
		{"a prefix from the notes", AuditIn{Turn{"nightly tick 12", []Use{use("Edit", `{}`)}}, rules}, AuditOut{}},
		{"a user rule", AuditIn{Turn{long, []Use{bash("cat main.go")}}, rules}, AuditOut{User: []string{"file read through the shell"}}},
		{"a user rule after a pipe", AuditIn{Turn{long, []Use{bash("ls | head x.md")}}, rules}, AuditOut{User: []string{"file read through the shell"}}},
		{"a user rule counted twice", AuditIn{Turn{long, []Use{bash("cat a.go"), bash("cat c.md")}}, rules}, AuditOut{User: []string{"file read through the shell (2 calls)"}}},
		{"a user rule counted", AuditIn{Turn{long, []Use{bash("cat a.go"), bash("head b.md"), bash("cat c.md")}}, rules}, AuditOut{User: []string{"file read through the shell (3 calls)"}}},
		{"a user rule needs its tool", AuditIn{Turn{long, []Use{use("Read", `{"command":"cat a.go"}`)}}, rules}, AuditOut{}},
		{"a user rule on another tool", AuditIn{Turn{long, []Use{use("Edit", `{"file_path":"go.LOCK"}`), use("kv_write", `{}`)}}, rules}, AuditOut{User: []string{"a lock file edited by hand"}}},
		{"all of them", AuditIn{Turn{"why?", []Use{use("Write", `{}`), bash("cat a.go")}}, rules},
			AuditOut{Unwritten: "Write x1", Unrecalled: true, User: []string{"file read through the shell"}}},
		{"no rules: the built-in checks alone", AuditIn{Turn{"a long enough prompt to be about something", []Use{use("Edit", `{}`)}}, Rules{}}, AuditOut{Unwritten: "Edit x1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Audit(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMissed(t *testing.T) {
	for _, c := range []struct {
		name string
		in   MissedIn
		want MissedOut
	}{
		{"nothing missed", MissedIn{}, MissedOut{}},
		{"two misses", MissedIn{[]string{"a", "b"}}, MissedOut{"last turn missed: a; b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Missed(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
