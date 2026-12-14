// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"reflect"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// ftKey is the counter key of a tool's word for a session and an agent (firsttools_words.md, "Plan", 4).
func ftKey(session, agent, word string) string {
	return "counter/hook/first-tools/" + sha16(session+"\x00"+agent) + "/" + sha16(word)
}

// The made-up registry: mytool with two help lines, run-check.sh with one.
var (
	mytoolNote   = store.KV{Key: "tools/mytool", Value: "mytool", Body: "# the tool's own help\nmytool instructions\n\nmytool --help"}
	runCheckNote = store.KV{Key: "tools/runcheck", Value: "run-check.sh", Body: "run-check.sh -h"}
	mytoolLines  = [][]string{{"mytool", "instructions"}, {"mytool", "--help"}}
	runLines     = [][]string{{"run-check.sh", "-h"}}
)

func mytoolUse(written string, help bool) Use {
	return Use{Name: "mytool", Word: "mytool", Written: written, Help: help, Key: ftKey("s1", "", "mytool"), Hash: sha16("mytool"), Lines: mytoolLines}
}

func TestPlan(t *testing.T) {
	reg := []store.KV{mytoolNote, runCheckNote}
	runUse := Use{Name: "runcheck", Word: "run-check.sh", Written: "~/bin/run-check.sh", Key: ftKey("s1", "", "run-check.sh"), Hash: sha16("run-check.sh"), Lines: runLines}
	one := func(u Use) PlanOut { return PlanOut{Uses: []Use{u}, Keys: []string{u.Key}} }
	for _, c := range []struct {
		name string
		in   PlanIn
		want PlanOut
	}{
		{"a use by its word", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool run x", Session: "s1"}, one(mytoolUse("mytool", false))},
		{"a use by a path, the word kept as written", PlanIn{Registry: reg, Prefix: "tools/", Command: "~/bin/run-check.sh all", Session: "s1"}, one(runUse)},
		{"a use by a relative path", PlanIn{Registry: reg, Prefix: "tools/", Command: "./mytool x", Session: "s1"}, one(mytoolUse("./mytool", false))},
		{"a use after assignments and runners", PlanIn{Registry: reg, Prefix: "tools/", Command: "X=1 timeout 5 mytool x", Session: "s1"}, one(mytoolUse("mytool", false))},
		{"a use inside bash -c", PlanIn{Registry: reg, Prefix: "tools/", Command: "bash -c 'mytool x'", Session: "s1"}, one(mytoolUse("mytool", false))},
		{"an argument is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "grep mytool f", Session: "s1"}, PlanOut{}},
		{"cat of a path is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "cat ./mytool", Session: "s1"}, PlanOut{}},
		{"ls of a path is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "ls /x/mytool", Session: "s1"}, PlanOut{}},
		{"git add of a path is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "git add sub/mytool", Session: "s1"}, PlanOut{}},
		{"command -v looks up, no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "command -v mytool", Session: "s1"}, PlanOut{}},
		{"command -V looks up, no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "command -V mytool", Session: "s1"}, PlanOut{}},
		{"type, which and hash name it, no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "type mytool; which mytool; hash mytool", Session: "s1"}, PlanOut{}},
		{"command NAME runs it, a use", PlanIn{Registry: reg, Prefix: "tools/", Command: "command mytool x", Session: "s1"}, one(mytoolUse("mytool", false))},
		{"a function definition is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool() { echo x; }", Session: "s1"}, PlanOut{}},
		{"a function definition with a space is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool () { echo x; }", Session: "s1"}, PlanOut{}},
		{"a function body's command is a use", PlanIn{Registry: reg, Prefix: "tools/", Command: "f() { mytool x; }", Session: "s1"}, one(mytoolUse("mytool", false))},
		{"a session id of another shape turns the piece off", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool x", Session: "s1\x00"}, PlanOut{}},
		{"an agent id of another shape turns the piece off", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool x", Session: "s1", Agent: "a/b"}, PlanOut{}},
		{"two tools, in the call's order", PlanIn{Registry: reg, Prefix: "tools/", Command: "~/bin/run-check.sh && mytool x", Session: "s1"},
			PlanOut{Uses: []Use{runUse, mytoolUse("mytool", false)}, Keys: []string{ftKey("s1", "", "run-check.sh"), ftKey("s1", "", "mytool")}}},
		{"a help call", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool --help", Session: "s1"}, one(mytoolUse("mytool", true))},
		{"a help call with its output joined", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool --help 2>&1", Session: "s1"}, one(mytoolUse("mytool", true))},
		{"a help call into a file", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool --help > f", Session: "s1"}, one(mytoolUse("mytool", true))},
		{"a help call by path, in a pipeline", PlanIn{Registry: reg, Prefix: "tools/", Command: "./mytool instructions | grep x", Session: "s1"}, one(mytoolUse("./mytool", true))},
		{"a help line with more words is no help call", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool --help x", Session: "s1"}, one(mytoolUse("mytool", false))},
		{"a quoted mention is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "echo 'mytool'", Session: "s1"}, PlanOut{}},
		{"a heredoc body is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "cat <<'X'\nmytool run\nX", Session: "s1"}, PlanOut{}},
		{"a longer word is no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool2 run", Session: "s1"}, PlanOut{}},
		{"no session, no use", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool run"}, PlanOut{}},
		{"a subagent has its own counter", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool run", Session: "s1", Agent: "a1"},
			one(Use{Name: "mytool", Word: "mytool", Written: "mytool", Key: ftKey("s1", "a1", "mytool"), Hash: sha16("mytool"), Lines: mytoolLines})},
		{"the session and the agent are apart in the key", PlanIn{Registry: reg, Prefix: "tools/", Command: "mytool run", Session: "s1-a", Agent: "b"},
			one(Use{Name: "mytool", Word: "mytool", Written: "mytool", Key: ftKey("s1-a", "b", "mytool"), Hash: sha16("mytool"), Lines: mytoolLines})},
		{"notes that do not read are skipped and named when the call uses a tool", PlanIn{Registry: []store.KV{
			{Key: "tools/a/b", Value: "mytool", Body: "mytool -h"},
			{Key: "tools/sp", Value: "my tool", Body: "my tool -h"},
			{Key: "tools/sl", Value: "bin/mytool", Body: "bin/mytool -h"},
			{Key: "tools/nohelp", Value: "mytool", Body: "mytool run\nother --help"},
			{Key: "tools/zz", Value: "mytool", Body: "mytool -h"},
		}, Prefix: "tools/", Command: "mytool x", Session: "s1"},
			PlanOut{Uses: []Use{{Name: "zz", Word: "mytool", Written: "mytool", Key: ftKey("s1", "", "mytool"), Hash: sha16("mytool"), Lines: [][]string{{"mytool", "-h"}}}},
				Keys: []string{ftKey("s1", "", "mytool")},
				Bad: []string{"tools/a/b: the name is not one segment", "tools/nohelp: line 1 is no help line", "tools/nohelp: line 2 is no help line",
					"tools/nohelp: no help line", "tools/sl: the value is not one word", "tools/sp: the value is not one word"}}},
		{"notes that do not read are not named when the call uses no tool", PlanIn{Registry: []store.KV{mytoolNote, {Key: "tools/sp", Value: "my tool", Body: "my tool -h"}},
			Prefix: "tools/", Command: "pwd", Session: "s1"}, PlanOut{}},
		{"the help shape: one help word second, then flags only", PlanIn{Registry: []store.KV{
			{Key: "tools/env", Value: "env", Body: "env rm -rf /tmp/x help"},
			{Key: "tools/git", Value: "git", Body: "git -c a=b help"},
			{Key: "tools/m", Value: "mytool", Body: "mytool instructions --core\nmytool help a\nmytool -x --help\nmytool help -a -b -c -d"},
			{Key: "tools/sh", Value: "sh", Body: "sh -c x;help\nbash -c id help"},
		}, Prefix: "tools/", Command: "env x; git y; sh z; mytool w", Session: "s1"},
			PlanOut{Uses: []Use{{Name: "m", Word: "mytool", Written: "mytool", Key: ftKey("s1", "", "mytool"), Hash: sha16("mytool"), Lines: [][]string{{"mytool", "instructions", "--core"}}}},
				Keys: []string{ftKey("s1", "", "mytool")},
				Bad: []string{"tools/env: line 1 is no help line", "tools/env: no help line", "tools/git: line 1 is no help line", "tools/git: no help line",
					"tools/m: line 2 is no help line", "tools/m: line 3 is no help line", "tools/m: line 4 is past the third",
					"tools/sh: line 1 is no help line", "tools/sh: line 2 is no help line", "tools/sh: no help line"}}},
		{"a fourth line is named, the rest kept; a second note of one word too", PlanIn{Registry: []store.KV{
			{Key: "tools/m", Value: "mytool", Body: "mytool -h\nmytool help a b c d e\nmytool help\nmytool instructions\nmytool --help"},
			{Key: "tools/n", Value: "mytool", Body: "mytool -h"},
		}, Prefix: "tools/", Command: "mytool x", Session: "s1"},
			PlanOut{Uses: []Use{{Name: "m", Word: "mytool", Written: "mytool", Key: ftKey("s1", "", "mytool"), Hash: sha16("mytool"), Lines: [][]string{{"mytool", "-h"}, {"mytool", "help"}}}},
				Keys: []string{ftKey("s1", "", "mytool")},
				Bad: []string{"tools/m: line 2 is no help line", "tools/m: line 4 is past the third", "tools/m: line 5 is past the third",
					"tools/n: the same tool as tools/m"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Plan(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// Say gives the domain the hooks' default cap when the caller sets none: the domain's rules are tested there.
func TestSayCapZeroIsTheDefaultCap(t *testing.T) {
	long := strings.Repeat("x", 3000)
	got := Say(SayIn{Results: []Result{{Tool: "mytool", Argv: []string{"mytool", "--help"}, Output: long}}})
	if want := ("first use of mytool in this session: mytool --help\n" + long)[:config.DefaultMaxField]; got.Context != want {
		t.Fatalf("got %d bytes, want the first %d", len(got.Context), config.DefaultMaxField)
	}
}
