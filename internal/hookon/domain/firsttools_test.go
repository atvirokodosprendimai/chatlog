// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

// ftKey is the counter key of a tool's word for a session and an agent (firsttools_words.md, "Plan", 4).
func ftKey(session, agent, word string) string {
	return "counter/hook/first-tools/" + hash(session+"\x00"+agent) + "/" + hash(word)
}

// The made-up registry: mytool with two help lines, run-check.sh with one.
var (
	mytoolNote   = Entry{Key: "tools/mytool", Value: "mytool", Body: "# the tool's own help\nmytool instructions\n\nmytool --help"}
	runCheckNote = Entry{Key: "tools/runcheck", Value: "run-check.sh", Body: "run-check.sh -h"}
	mytoolLines  = [][]string{{"mytool", "instructions"}, {"mytool", "--help"}}
	runLines     = [][]string{{"run-check.sh", "-h"}}
)

func mytoolUse(written string, help bool) Use {
	return Use{Name: "mytool", Word: "mytool", Written: written, Help: help, Key: ftKey("s1", "", "mytool"), Hash: hash("mytool"), Lines: mytoolLines}
}

func cmd(words ...string) Command { return Command{Name: words[0], Words: words} }

func TestPlan(t *testing.T) {
	reg := []Entry{mytoolNote, runCheckNote}
	runUse := Use{Name: "runcheck", Word: "run-check.sh", Written: "~/bin/run-check.sh", Key: ftKey("s1", "", "run-check.sh"), Hash: hash("run-check.sh"), Lines: runLines}
	one := func(u Use) PlanOut { return PlanOut{Uses: []Use{u}, Keys: []string{u.Key}} }
	in := func(session string, cmds ...Command) PlanIn {
		return PlanIn{Registry: reg, Prefix: "tools/", Commands: cmds, Session: session}
	}
	for _, c := range []struct {
		name string
		in   PlanIn
		want PlanOut
	}{
		{"a use by its word", in("s1", cmd("mytool", "run", "x")), one(mytoolUse("mytool", false))},
		{"a use by a path, the word kept as written", in("s1", cmd("~/bin/run-check.sh", "all")), one(runUse)},
		{"a use by a relative path", in("s1", cmd("./mytool", "x")), one(mytoolUse("./mytool", false))},
		{"an argument is no use", in("s1", cmd("grep", "mytool", "f")), PlanOut{}},
		{"a longer word is no use", in("s1", cmd("mytool2", "run")), PlanOut{}},
		{"no commands, no use", in("s1"), PlanOut{}},
		{"no session, no use", in("", cmd("mytool", "run")), PlanOut{}},
		{"a session id of another shape turns the piece off", in("s1\x00", cmd("mytool", "x")), PlanOut{}},
		{"an agent id of another shape turns the piece off", PlanIn{Registry: reg, Prefix: "tools/", Commands: []Command{cmd("mytool", "x")}, Session: "s1", Agent: "a/b"}, PlanOut{}},
		{"two tools, in the call's order", in("s1", cmd("~/bin/run-check.sh"), cmd("mytool", "x")),
			PlanOut{Uses: []Use{runUse, mytoolUse("mytool", false)}, Keys: []string{ftKey("s1", "", "run-check.sh"), ftKey("s1", "", "mytool")}}},
		{"the same tool twice is one use", in("s1", cmd("mytool", "a"), cmd("mytool", "b")), one(mytoolUse("mytool", false))},
		{"a help call", in("s1", cmd("mytool", "--help")), one(mytoolUse("mytool", true))},
		{"a help call by path", in("s1", cmd("./mytool", "instructions")), one(mytoolUse("./mytool", true))},
		{"a help line with more words is no help call", in("s1", cmd("mytool", "--help", "x")), one(mytoolUse("mytool", false))},
		{"a help call in another command of the call", in("s1", cmd("mytool", "run"), cmd("mytool", "--help")), one(mytoolUse("mytool", true))},
		{"a subagent has its own counter", PlanIn{Registry: reg, Prefix: "tools/", Commands: []Command{cmd("mytool", "run")}, Session: "s1", Agent: "a1"},
			one(Use{Name: "mytool", Word: "mytool", Written: "mytool", Key: ftKey("s1", "a1", "mytool"), Hash: hash("mytool"), Lines: mytoolLines})},
		{"notes that do not read are skipped and named when the call uses a tool", PlanIn{Registry: []Entry{
			{Key: "tools/a/b", Value: "mytool", Body: "mytool -h"},
			{Key: "tools/sp", Value: "my tool", Body: "my tool -h"},
			{Key: "tools/sl", Value: "bin/mytool", Body: "bin/mytool -h"},
			{Key: "tools/nohelp", Value: "mytool", Body: "mytool run\nother --help"},
			{Key: "tools/zz", Value: "mytool", Body: "mytool -h"},
		}, Prefix: "tools/", Commands: []Command{cmd("mytool", "x")}, Session: "s1"},
			PlanOut{Uses: []Use{{Name: "zz", Word: "mytool", Written: "mytool", Key: ftKey("s1", "", "mytool"), Hash: hash("mytool"), Lines: [][]string{{"mytool", "-h"}}}},
				Keys: []string{ftKey("s1", "", "mytool")},
				Bad: []string{"tools/a/b: the name is not one segment", "tools/nohelp: line 1 is no help line", "tools/nohelp: line 2 is no help line",
					"tools/nohelp: no help line", "tools/sl: the value is not one word", "tools/sp: the value is not one word"}}},
		{"notes that do not read are not named when the call uses no tool", PlanIn{Registry: []Entry{mytoolNote, {Key: "tools/sp", Value: "my tool", Body: "my tool -h"}},
			Prefix: "tools/", Commands: []Command{cmd("pwd")}, Session: "s1"}, PlanOut{}},
		{"the help shape: one help word second, then flags only", PlanIn{Registry: []Entry{
			{Key: "tools/env", Value: "env", Body: "env rm -rf /tmp/x help"},
			{Key: "tools/git", Value: "git", Body: "git -c a=b help"},
			{Key: "tools/m", Value: "mytool", Body: "mytool instructions --core\nmytool help a\nmytool -x --help\nmytool help -a -b -c -d"},
			{Key: "tools/sh", Value: "sh", Body: "sh -c x;help\nbash -c id help"},
		}, Prefix: "tools/", Commands: []Command{cmd("env", "x"), cmd("git", "y"), cmd("sh", "z"), cmd("mytool", "w")}, Session: "s1"},
			PlanOut{Uses: []Use{{Name: "m", Word: "mytool", Written: "mytool", Key: ftKey("s1", "", "mytool"), Hash: hash("mytool"), Lines: [][]string{{"mytool", "instructions", "--core"}}}},
				Keys: []string{ftKey("s1", "", "mytool")},
				Bad: []string{"tools/env: line 1 is no help line", "tools/env: no help line", "tools/git: line 1 is no help line", "tools/git: no help line",
					"tools/m: line 2 is no help line", "tools/m: line 3 is no help line", "tools/m: line 4 is past the third",
					"tools/sh: line 1 is no help line", "tools/sh: line 2 is no help line", "tools/sh: no help line"}}},
		{"a fourth line is named, the rest kept; a second note of one word too", PlanIn{Registry: []Entry{
			{Key: "tools/m", Value: "mytool", Body: "mytool -h\nmytool help a b c d e\nmytool help\nmytool instructions\nmytool --help"},
			{Key: "tools/n", Value: "mytool", Body: "mytool -h"},
		}, Prefix: "tools/", Commands: []Command{cmd("mytool", "x")}, Session: "s1"},
			PlanOut{Uses: []Use{{Name: "m", Word: "mytool", Written: "mytool", Key: ftKey("s1", "", "mytool"), Hash: hash("mytool"), Lines: [][]string{{"mytool", "-h"}, {"mytool", "help"}}}},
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

func TestDecide(t *testing.T) {
	key, h := ftKey("s1", "", "mytool"), hash("mytool")
	plan := func(uses ...Use) PlanOut { return PlanOut{Uses: uses} }
	tool := func(name string) Use {
		return Use{Name: name, Word: name, Written: name, Key: "k/" + name, Hash: "h" + name, Lines: [][]string{{name, "-h"}}}
	}
	run := func(written string) Use {
		return Use{Name: "runcheck", Word: "run-check.sh", Written: written, Key: "k", Hash: "h", Lines: runLines}
	}
	ran := func(argv0 string) DecideOut {
		return DecideOut{Runs: []Run{{Tool: "runcheck", Argv: [][]string{{argv0, "-h"}}}},
			Moves: map[string]int64{"k": 1}, Rows: []Row{{Tool: "first/runcheck", Input: "run key=h"}}}
	}
	for _, c := range []struct {
		name string
		in   DecideIn
		want DecideOut
	}{
		{"a first use runs each help line, the bare word through PATH, and counts", DecideIn{Plan: plan(mytoolUse("mytool", false))},
			DecideOut{Runs: []Run{{Tool: "mytool", Argv: [][]string{{"mytool", "instructions"}, {"mytool", "--help"}}}},
				Moves: map[string]int64{key: 1}, Rows: []Row{{Tool: "first/mytool", Input: "run key=" + h}}}},
		{"a relative path runs the bare word", DecideIn{Plan: plan(run("./run-check.sh"))}, ran("run-check.sh")},
		{"a relative path in a directory runs the bare word", DecideIn{Plan: plan(run("sub/run-check.sh"))}, ran("run-check.sh")},
		{"an absolute path runs as written", DecideIn{Plan: plan(run("/opt/bin/run-check.sh"))}, ran("/opt/bin/run-check.sh")},
		{"a leading ~/ runs as written, and counts", DecideIn{Plan: plan(run("~/bin/run-check.sh"))}, ran("~/bin/run-check.sh")},
		{"a use counted already does nothing", DecideIn{Plan: plan(mytoolUse("mytool", false)), Counts: map[string]int64{key: 1}}, DecideOut{}},
		{"a help call counts and runs nothing", DecideIn{Plan: plan(mytoolUse("mytool", true))},
			DecideOut{Moves: map[string]int64{key: 1}, Rows: []Row{{Tool: "first/mytool", Input: "count key=" + h}}}},
		{"a help call counted already counts again", DecideIn{Plan: plan(mytoolUse("mytool", true)), Counts: map[string]int64{key: 1}},
			DecideOut{Moves: map[string]int64{key: 1}, Rows: []Row{{Tool: "first/mytool", Input: "count key=" + h}}}},
		{"a denied call runs and counts nothing", DecideIn{Plan: plan(mytoolUse("mytool", false)), Denied: true}, DecideOut{}},
		{"at most three tools run, the fourth waits uncounted", DecideIn{Plan: plan(tool("a"), tool("b"), tool("c"), tool("d"))},
			DecideOut{Runs: []Run{{Tool: "a", Argv: [][]string{{"a", "-h"}}}, {Tool: "b", Argv: [][]string{{"b", "-h"}}}, {Tool: "c", Argv: [][]string{{"c", "-h"}}}},
				Moves: map[string]int64{"k/a": 1, "k/b": 1, "k/c": 1},
				Rows:  []Row{{Tool: "first/a", Input: "run key=ha"}, {Tool: "first/b", Input: "run key=hb"}, {Tool: "first/c", Input: "run key=hc"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Decide(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestSay(t *testing.T) {
	help := []string{"mytool", "--help"}
	head := "first use of mytool in this session: mytool --help"
	for _, c := range []struct {
		name string
		in   SayIn
		want string
	}{
		{"the output under its line", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: "usage: mytool [flags]\n  -x  do x\n"}}, Cap: 1000}, head + "\nusage: mytool [flags]\n  -x  do x"},
		{"control bytes and terminal escapes removed", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: "\x1b[1musage\x1b[0m:\x07 mytool\r\n\x1b]0;title\x07x\x00\n"}}, Cap: 1000}, head + "\nusage: mytool\nx"},
		{"DCS, APC, format characters and tags removed", SayIn{Results: []Result{{Tool: "mytool", Argv: help,
			Output: "a\x1bPq#0;2;0;0;0\x1b\\b\x1b_hidden\x1b\\c\u202ed\u200be\U000E0041f"}}, Cap: 1000}, head + "\nabcdef"},
		{"the head line is cleaned too", SayIn{Results: []Result{{Tool: "my\x1b[2Jtool", Argv: []string{"my\ntool", "--he\u202elp"}, Output: "ok"}}, Cap: 1000}, "first use of mytool in this session: my tool --help\nok"},
		{"line and paragraph separators removed", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: "a b c\u0085d"}}, Cap: 1000}, head + "\nabcd"},
		{"an empty output is one line", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: " \n"}}, Cap: 1000}, head + ": no output"},
		{"an exit not 0 keeps the output with a note", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: "usage: mytool\n", Exit: 2}}, Cap: 1000}, "first use of mytool in this session: mytool --help (exit 2)\nusage: mytool"},
		{"an exit not 0 with no output is one line", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Exit: 2}}, Cap: 1000}, head + ": exit 2"},
		{"not found is one line", SayIn{Results: []Result{{Tool: "mytool", Argv: help, NotFound: true}}, Cap: 1000}, head + ": not found"},
		{"a timeout is one line", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: "partial", Timeout: true}}, Cap: 1000}, head + ": timed out"},
		{"not run is one line with why", SayIn{Results: []Result{{Tool: "mytool", Argv: help, NotRun: "deadline"}}, Cap: 1000}, head + ": not run (deadline)"},
		{"several runs, one cap for the whole text", SayIn{Results: []Result{
			{Tool: "mytool", Argv: help, Output: "aaaa"}, {Tool: "runcheck", Argv: []string{"run-check.sh", "-h"}, Output: "bbbb"}}, Cap: 60}, head + "\naaaa\nfirs"},
		{"no results, no text", SayIn{Cap: 1000}, ""},
		{"a cap of 0 says nothing: the shell makes the default", SayIn{Results: []Result{{Tool: "mytool", Argv: help, Output: "x"}}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Say(c.in).Context; got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestHelpArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want bool
	}{
		{"help word alone", []string{"--help"}, true},
		{"instructions with flags", []string{"instructions", "--core", "-x=1"}, true},
		{"none", nil, false},
		{"a word that is no help word", []string{"run"}, false},
		{"a fourth flag", []string{"help", "-a", "-b", "-c", "-d"}, false},
		{"a flag that is no flag", []string{"help", "$(id)"}, false},
		{"help word not first", []string{"-x", "--help"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := HelpArgs(c.args); got != c.want {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}
