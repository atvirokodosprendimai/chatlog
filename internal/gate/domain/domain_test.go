// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

// testPorts are the shell's functions made up in the same shapes: the two pattern forms, the text of a call, a clip on
// a rune boundary, and a text that prints its name and sorted vars.
var testPorts = Ports{
	ToolRX: func(s string) (*regexp.Regexp, error) {
		if _, err := regexp.Compile(s); err != nil {
			return nil, err
		}
		return regexp.Compile(`^(?:` + s + `)$`)
	},
	InputRX: func(s string) (*regexp.Regexp, error) { return regexp.Compile(`(?im)` + s) },
	Text: func(tool string, input json.RawMessage) string {
		var v struct {
			Command string `json:"command"`
		}
		if tool == "Bash" && json.Unmarshal(input, &v) == nil && v.Command != "" {
			return v.Command
		}
		return string(input)
	},
	Clip: func(s string, n int) string {
		if len(s) <= n {
			return s
		}
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		return s[:n]
	},
	Say: func(name string, vars map[string]string) string {
		var kv []string
		for k, v := range vars {
			kv = append(kv, k+"="+v)
		}
		sort.Strings(kv)
		return name + " " + strings.Join(kv, " ")
	},
}

var testConfig = Config{Hooks: "hook/", Helper: "helper", Helpers: []string{"helper"}, Situations: "case/", GlobalPrefix: "global/"}

func gatesOf(t *testing.T, pairs ...string) Gates {
	t.Helper()
	var kvs []KV
	for i := 0; i < len(pairs); i += 2 {
		kvs = append(kvs, KV{pairs[i], pairs[i+1]})
	}
	p := Parse(ParseIn{KVs: kvs, Config: testConfig, Ports: testPorts})
	if len(p.Bad) > 0 {
		t.Fatalf("bad notes: %v", p.Bad)
	}
	return p.Gates
}

func use(name, input string) Use { return Use{Name: name, Input: json.RawMessage(input)} }

func bash(c string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": c})
	return b
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestParse(t *testing.T) {
	for _, c := range []struct {
		name    string
		notes   []string
		wantOn  string
		wantBad []string
	}{
		{"no notes, no gate", nil, "", nil},
		{"off and a parameter alone turn nothing on", []string{"hook/gate/wake", "off", "hook/gate/act/tool", "Edit"}, "", nil},
		{"every gate on", []string{"hook/gate/wake", "on", "hook/gate/act", "ON", "hook/gate/look", "on", "hook/gate/lookmcp", "on", "hook/gate/recall", "on"}, "wake act look lookmcp recall", nil},
		{"a bad parameter keeps its gate off", []string{"hook/gate/wake", "on", "hook/gate/wake/below", "x", "hook/gate/act", "on", "hook/gate/act/bash", "("}, "", []string{"hook/gate/wake/below", "hook/gate/act/bash"}},
		{"an unknown gate and an unknown parameter", []string{"hook/gate/nope", "on", "hook/gate/look", "on", "hook/gate/look/color", "red"}, "", []string{"hook/gate/nope", "hook/gate/look/color"}},
		{"wake is neither on nor off", []string{"hook/gate/wake", "yes"}, "", []string{"hook/gate/wake"}},
		{"below under 0", []string{"hook/gate/wake", "on", "hook/gate/wake/below", "-1"}, "", []string{"hook/gate/wake/below"}},
		{"below over 100", []string{"hook/gate/wake", "on", "hook/gate/wake/below", "101"}, "", []string{"hook/gate/wake/below"}},
		{"look n 0", []string{"hook/gate/look", "on", "hook/gate/look/n", "0"}, "", []string{"hook/gate/look/n"}},
		{"look nhigh 0", []string{"hook/gate/look", "on", "hook/gate/look/nhigh", "0"}, "", []string{"hook/gate/look/nhigh"}},
		{"lookmcp high not a number", []string{"hook/gate/lookmcp", "on", "hook/gate/lookmcp/high", "x"}, "", []string{"hook/gate/lookmcp/high"}},
		{"act tool closes its own group", []string{"hook/gate/act", "on", "hook/gate/act/tool", "a)|(b"}, "", []string{"hook/gate/act/tool"}},
		{"high 0 is no high mark", []string{"hook/gate/look", "on", "hook/gate/look/high", "0"}, "look", nil},
		{"autorecall neither on nor off", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "maybe"}, "", []string{"hook/gate/act/autorecall"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var kvs []KV
			for i := 0; i < len(c.notes); i += 2 {
				kvs = append(kvs, KV{c.notes[i], c.notes[i+1]})
			}
			p := Parse(ParseIn{KVs: kvs, Config: testConfig, Ports: testPorts})
			if got := strings.Join(p.Gates.On(), " "); got != c.wantOn {
				t.Errorf("on %q, want %q", got, c.wantOn)
			}
			for _, k := range c.wantBad {
				if !slices.Contains(p.Bad, k) {
					t.Errorf("%s not named in %v", k, p.Bad)
				}
			}
			if len(c.wantBad) == 0 && len(p.Bad) > 0 {
				t.Errorf("bad %v, want none", p.Bad)
			}
		})
	}
}

func TestNamesAndDefaultsAgree(t *testing.T) {
	if len(Names) != len(defaults) {
		t.Fatalf("%d names, %d defaults", len(Names), len(defaults))
	}
	for _, n := range Names {
		if g := gatesOf(t, "hook/gate/"+n, "on"); len(g.On()) != 1 || g.On()[0] != n {
			t.Errorf("%s on with its defaults: %v", n, g.On())
		}
	}
}

func TestRoleDefault(t *testing.T) {
	cfg := Config{Helper: "finder", Helpers: []string{"finder", "reviewer"}, ToolExtra: `mcp__.*__pen_write`, BashExtra: `\bpen\s+write\b`}
	for _, c := range []struct {
		name        string
		cfg         Config
		gate, param string
		want        string
	}{
		{"wake tool", cfg, Wake, "tool", defaults[Wake]["tool"] + `|mcp__.*__pen_write`},
		{"act bash", cfg, Act, "bash", defaults[Act]["bash"] + `|\bpen\s+write\b`},
		{"no extra", Config{}, Wake, "bash", defaults[Wake]["bash"]},
		{"other gate", cfg, Look, "bash", defaults[Look]["bash"]},
		{"other param", cfg, Wake, "pass", defaults[Wake]["pass"]},
		{"scout", cfg, Look, "scout", "finder"},
		{"agents", cfg, Act, "agents", "finder,reviewer"},
	} {
		if got := roleDefault(c.cfg, c.gate, c.param); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestActRecall(t *testing.T) {
	for _, c := range []struct {
		name   string
		cfg    Config
		scouts []string
	}{
		{"a helper role", Config{Helper: "finder"}, []string{"finder"}},
		{"no helper role", Config{}, nil},
	} {
		got := ActRecall(ActRecallIn{Config: c.cfg, Ports: testPorts})
		if !slices.Equal(got.Scouts, c.scouts) || got.Recall == nil || !got.Recall.MatchString("mcp__chatlog__kv_search") {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestPreToolUse(t *testing.T) {
	owed := []string{"wake"}
	plain := Turn{Prompt: "fix it", Uses: []Use{use("Read", `{}`)}}
	withRecall := Turn{Prompt: "fix it", Uses: []Use{use("mcp__chatlog__kv_search", `{"query":"x"}`)}}
	withScout := Turn{Prompt: "fix it", Uses: []Use{use("Agent", `{"subagent_type":"helper"}`)}}
	grep := use("Bash", string(bash("grep -rn x .")))
	lookTurn := func(n int, extra ...Use) Turn {
		var u []Use
		for range n {
			u = append(u, grep)
		}
		return Turn{Prompt: "where is x", Uses: append(u, extra...)}
	}
	mcpTurn := Turn{Prompt: "q", Uses: []Use{use("mcp__chatlog__chat_search", `{}`), use("mcp__chatlog__kv_search", `{}`), use("mcp__chatlog__chat_get", `{}`)}}
	for _, c := range []struct {
		name  string
		notes []string
		call  CallIn
		deny  string // a part of the refusal; "" passes
		ctx   string // a part of the reminder; "" none
	}{
		{"wake: an edit while owed and small", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Input: raw(`{"file_path":"a"}`), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: names the done key", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Owed: owed, UsedPct: 3}, "done_key=case/wake/done", ""},
		{"wake: names the session's done key", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Owed: owed, UsedPct: 3, Session: "ab12cd34"}, "done_key=case/wake/done/ab12cd34", ""},
		{"wake: a commit on line 2", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("cd x\ngit commit -m y"), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: nothing owed", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Input: raw(`{}`), UsedPct: 5}, "", ""},
		{"wake: at the threshold", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Input: raw(`{}`), Owed: owed, UsedPct: 15}, "", ""},
		{"wake: context unknown", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Input: raw(`{}`), Owed: owed, UsedPct: -1}, "", ""},
		{"wake: a read", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Read", Input: raw(`{"file_path":"a"}`), Owed: owed, UsedPct: 5}, "", ""},
		{"wake: a shell read", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("ls -la"), Owed: owed, UsedPct: 5}, "", ""},
		{"wake: the wake's own step", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("chatlog wake --dump /tmp/x > /tmp/out"), Owed: owed, UsedPct: 5}, "", ""},
		{"wake: a change chained after the wake's step", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("chatlog wake --dump /tmp/x && git commit -m y"), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: writing the done key", []string{"hook/gate/wake", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"case/wake/done":"LOADED"}}`), Owed: owed, UsedPct: 5}, "", ""},
		{"wake: a global done key", []string{"hook/gate/wake", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"global/case/wake/done":"L"}}`), Owed: owed, UsedPct: 5}, "", ""},
		{"wake: another note", []string{"hook/gate/wake", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"now/x":"y"}}`), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: a done key with a delete", []string{"hook/gate/wake", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"case/wake/done":"L"},"del":["rule/a"]}`), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: an empty set", []string{"hook/gate/wake", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{}}`), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: a subagent's edit", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Edit", Input: raw(`{}`), Owed: owed, UsedPct: 5, Subagent: true}, "", ""},
		{"wake: below=50 refuses at 40", []string{"hook/gate/wake", "on", "hook/gate/wake/below", "50"}, CallIn{Tool: "Edit", Owed: owed, UsedPct: 40}, "gate-wake", ""},
		{"wake: a push from another directory", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("git -C repo push"), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: a redirect into a file", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("echo x > ~/f"), Owed: owed, UsedPct: 5}, "gate-wake", ""},
		{"wake: a read that drops its errors", []string{"hook/gate/wake", "on"}, CallIn{Tool: "Bash", Input: bash("grep x f 2>/dev/null"), Owed: owed, UsedPct: 5}, "", ""},

		{"act: an edit before any recall", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Input: raw(`{}`), Turn: plain, HasTurn: true}, "gate-act", ""},
		{"act: a commit on line 2", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Bash", Input: bash("cd /x\ngit commit -m y"), Turn: plain, HasTurn: true}, "gate-act", ""},
		{"act: an agent that is not a helper", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Agent", Input: raw(`{"subagent_type":"general-purpose"}`), Turn: plain, HasTurn: true}, "gate-act", ""},
		{"act: a Task agent that is not a helper", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Task", Input: raw(`{"subagent_type":"general-purpose"}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, "gate-act", ""},
		{"act: after a recall", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Input: raw(`{}`), Turn: withRecall, HasTurn: true}, "", ""},
		{"act: after a helper", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Input: raw(`{}`), Turn: withScout, HasTurn: true}, "", ""},
		{"act: after a Task helper", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Turn: Turn{Prompt: "go", Uses: []Use{use("Task", `{"subagent_type":"helper"}`)}}, HasTurn: true}, "", ""},
		{"act: a read", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Bash", Input: bash("ls"), Turn: plain, HasTurn: true}, "", ""},
		{"act: starting a helper", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Agent", Input: raw(`{"subagent_type":"helper"}`), Turn: plain, HasTurn: true}, "", ""},
		{"act: starting a Task helper", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Task", Input: raw(`{"subagent_type":"helper"}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, "", ""},
		{"act: a helper start counts as the recall when agents lists none", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/act/agents", ""}, CallIn{Tool: "Agent", Input: raw(`{"subagent_type":"helper"}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, "", ""},
		{"act: a skipped prompt", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/act/skip", "^auto tick:"}, CallIn{Tool: "Edit", Input: raw(`{}`), Turn: Turn{Prompt: "auto tick: x"}, HasTurn: true}, "", ""},
		{"act: no turn read", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off"}, CallIn{Tool: "Edit", Turn: plain}, "", ""},
		{"act: autorecall off with spaces and case", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", " Off "}, CallIn{Tool: "Agent", Input: raw(`{"subagent_type":"general-purpose"}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, "gate-act", ""},

		{"look: the 2nd lookup is free", []string{"hook/gate/look", "on", "hook/gate/look/pass", `^rg --files`}, CallIn{Tool: "Bash", Input: bash("grep -rn y ."), Turn: lookTurn(1), HasTurn: true, UsedPct: 10}, "", ""},
		{"look: the 3rd is the reminder", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("find . -name y"), Turn: lookTurn(2), HasTurn: true, UsedPct: 10}, "", "n=3"},
		{"look: the 4th is refused", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("rg y"), Turn: lookTurn(3), HasTurn: true, UsedPct: 10}, "gate-look-deny gate=look n=4", ""},
		{"look: a scout ran", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("rg y"), Turn: lookTurn(3, use("Agent", `{"subagent_type":"helper"}`)), HasTurn: true, UsedPct: 10}, "", ""},
		{"look: the pass pattern", []string{"hook/gate/look", "on", "hook/gate/look/pass", `^rg --files`}, CallIn{Tool: "Bash", Input: bash("rg --files"), Turn: lookTurn(3), HasTurn: true, UsedPct: 10}, "", ""},
		{"look: a subagent's lookups are never counted", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("grep -rn y ."), Turn: lookTurn(5), HasTurn: true, UsedPct: 10, Subagent: true}, "", ""},
		{"look: a grep inside a pipe is work", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("go test ./... | grep FAIL"), Turn: lookTurn(5), HasTurn: true, UsedPct: 10}, "", ""},
		{"look: a heredoc body is text", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("cat <<EOF > brief\ngrep x\nEOF"), Turn: lookTurn(5), HasTurn: true, UsedPct: 10}, "", ""},
		{"look: over the high mark the 1st is the reminder", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("grep x"), Turn: lookTurn(0), HasTurn: true, UsedPct: 30}, "", "n=1"},
		{"look: over the high mark the 2nd is refused", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("grep x"), Turn: lookTurn(1), HasTurn: true, UsedPct: 30}, "gate-look-deny gate=look n=2", ""},
		{"look: the call is counted once when the transcript has it", []string{"hook/gate/look", "on"}, CallIn{Tool: "Bash", Input: bash("grep c"), ToolUseID: "t3", HasTurn: true, UsedPct: 1,
			Turn: Turn{Uses: []Use{{Name: "Bash", Input: bash("grep a"), ID: "t1"}, {Name: "Bash", Input: bash("grep b"), ID: "t2"}, {Name: "Bash", Input: bash("grep c"), ID: "t3"}}}}, "", "n=3"},
		{"lookmcp: the 4th chatlog lookup", []string{"hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__chat_get", Turn: mcpTurn, HasTurn: true, UsedPct: 5}, "gate=lookmcp", ""},
		{"lookmcp: a write is not a lookup", []string{"hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__kv_write", Turn: mcpTurn, HasTurn: true, UsedPct: 5}, "", ""},

		{"free: the recall act asks for costs no lookup", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__chat_search", ToolUseID: "c1", Turn: Turn{Prompt: "q", Uses: []Use{{Name: "mcp__chatlog__chat_search", Input: raw(`{}`), ID: "c1"}}}, HasTurn: true, UsedPct: 40}, "", ""},
		{"free: the next lookup is #1", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__kv_search", ToolUseID: "k1", Turn: Turn{Prompt: "q", Uses: []Use{{Name: "mcp__chatlog__chat_search", Input: raw(`{}`), ID: "c1"}}}, HasTurn: true, UsedPct: 40}, "", "n=1"},
		{"free: lookmcp still counts what follows", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__chat_get", Turn: Turn{Prompt: "q", Uses: []Use{use("mcp__chatlog__chat_search", `{}`), use("mcp__chatlog__kv_search", `{}`)}}, HasTurn: true, UsedPct: 40}, "gate-look-deny gate=lookmcp n=2", ""},
		{"free: act off frees nothing", []string{"hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__kv_search", Turn: Turn{Prompt: "q", Uses: []Use{use("mcp__chatlog__chat_search", `{}`)}}, HasTurn: true, UsedPct: 40}, "gate-look-deny gate=lookmcp n=2", ""},
		{"free: after a kv_read the lookup is counted", []string{"hook/gate/act", "on", "hook/gate/act/autorecall", "off", "hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__chat_search", Turn: Turn{Prompt: "q", Uses: []Use{use("mcp__chatlog__kv_read", `{}`)}}, HasTurn: true, UsedPct: 40}, "", "n=1"},
		{"free: a skipped prompt frees nothing", []string{"hook/gate/act", "on", "hook/gate/act/skip", "^auto tick:", "hook/gate/lookmcp", "on"}, CallIn{Tool: "mcp__chatlog__chat_search", Turn: Turn{Prompt: "auto tick: x"}, HasTurn: true, UsedPct: 40}, "", "n=1"},

		{"loosen: turning gates off passes", []string{"hook/gate/act", "on", "hook/gate/act/tool", ".*", "hook/gate/act/recall", "", "hook/gate/act/agents", "", "hook/gate/wake", "on", "hook/gate/wake/tool", ".*", "hook/gate/wake/below", "100"},
			CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"hook/gate/act":"off","global/hook/gate/wake":"OFF"}}`), Turn: Turn{Prompt: "x"}, HasTurn: true, Owed: owed, UsedPct: 50}, "", ""},
		{"loosen: deleting gate notes passes", []string{"hook/gate/act", "on", "hook/gate/act/tool", ".*", "hook/gate/act/recall", ""},
			CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"del":["hook/gate/act","hook/gate/act/tool"]}`), Turn: Turn{Prompt: "x"}, HasTurn: true}, "", ""},
		{"loosen: turning a gate on is refused", []string{"hook/gate/act", "on", "hook/gate/act/tool", ".*", "hook/gate/act/recall", "", "hook/gate/act/autorecall", "off"},
			CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"hook/gate/act":"on"}}`), Turn: Turn{Prompt: "x"}, HasTurn: true}, "gate-act", ""},
		{"loosen: a parameter set to off is refused", []string{"hook/gate/act", "on", "hook/gate/act/tool", ".*", "hook/gate/act/recall", "", "hook/gate/act/autorecall", "off"},
			CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"hook/gate/act/tool":"off"}}`), Turn: Turn{Prompt: "x"}, HasTurn: true}, "gate-act", ""},
		{"loosen: off beside another note is refused", []string{"hook/gate/act", "on", "hook/gate/act/tool", ".*", "hook/gate/act/recall", "", "hook/gate/act/autorecall", "off"},
			CallIn{Tool: "mcp__chatlog__kv_write", Input: raw(`{"set":{"hook/gate/act":"off","now/x":"y"}}`), Turn: Turn{Prompt: "x"}, HasTurn: true}, "gate-act", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := gatesOf(t, c.notes...).PreToolUse(c.call)
			if (c.deny == "") != (d.Deny == "") || !strings.Contains(d.Deny, c.deny) {
				t.Errorf("deny %q, want %q", d.Deny, c.deny)
			}
			if (c.ctx == "") != (d.Context == "") || !strings.Contains(d.Context, c.ctx) {
				t.Errorf("context %q, want %q", d.Context, c.ctx)
			}
			if d.Recall != "" {
				t.Errorf("recall %q with autorecall off or not asked", d.Recall)
			}
		})
	}
}

func TestStop(t *testing.T) {
	ask := Turn{Prompt: "why is it red?", Uses: []Use{use("Read", `{}`)}}
	for _, c := range []struct {
		name   string
		in     StopIn
		blocks bool
	}{
		{"a question, no recall", StopIn{Turn: ask, HasTurn: true}, true},
		{"already blocked once", StopIn{Turn: ask, HasTurn: true, StopHookActive: true}, false},
		{"no question", StopIn{Turn: Turn{Prompt: "fix it"}, HasTurn: true}, false},
		{"a question and a recall", StopIn{Turn: Turn{Prompt: "why?", Uses: []Use{use("mcp__chatlog__chat_search", `{}`)}}, HasTurn: true}, false},
		{"a question and a helper", StopIn{Turn: Turn{Prompt: "why?", Uses: []Use{use("Agent", `{"subagent_type":"helper"}`)}}, HasTurn: true}, false},
		{"no turn read", StopIn{Turn: ask}, false},
	} {
		got := gatesOf(t, "hook/gate/recall", "on").Stop(c.in)
		if (got != "") != c.blocks {
			t.Errorf("%s: block=%q, want %v", c.name, got, c.blocks)
		}
	}
}

func TestEachGateSetOffAnswersNothing(t *testing.T) {
	ask := Turn{Prompt: "why?", Uses: []Use{use("Bash", string(bash("grep a"))), use("Bash", string(bash("grep b"))), use("Bash", string(bash("grep c"))),
		use("mcp__chatlog__chat_get", `{}`), use("mcp__chatlog__chat_get", `{}`), use("mcp__chatlog__chat_get", `{}`)}}
	for _, name := range Names {
		for _, v := range []string{"on", "off"} {
			g := gatesOf(t, PrefixOf("hook/")+name, v)
			pre := []Decision{
				g.PreToolUse(CallIn{Tool: "Edit", Owed: []string{"w"}, UsedPct: 1, Turn: Turn{Prompt: "why?"}, HasTurn: true}),
				g.PreToolUse(CallIn{Tool: "Bash", Input: bash("grep d"), Turn: ask, HasTurn: true, UsedPct: 1}),
				g.PreToolUse(CallIn{Tool: "mcp__chatlog__chat_get", Turn: ask, HasTurn: true, UsedPct: 1}),
			}
			stop := g.Stop(StopIn{Turn: ask, HasTurn: true})
			answered := stop != ""
			for _, d := range pre {
				answered = answered || d.Deny != "" || d.Context != "" || d.Recall != ""
			}
			if answered != (v == "on") {
				t.Errorf("%s = %s: answered %v (%+v, stop %q)", name, v, answered, pre, stop)
			}
		}
	}
}

func TestNeeds(t *testing.T) {
	g := gatesOf(t, "hook/gate/wake", "on", "hook/gate/act", "on", "hook/gate/look", "on")
	for _, c := range []struct {
		name            string
		tool            string
		input           json.RawMessage
		sub             bool
		turn, pct, owed bool
	}{
		{"a read needs nothing", "Read", raw(`{}`), false, false, false, false},
		{"an edit", "Edit", raw(`{}`), false, true, true, true},
		{"a lookup", "Bash", bash("grep x ."), false, true, true, false},
		{"a subagent's edit is not the wake's", "Edit", raw(`{}`), true, true, false, false},
	} {
		turn, pct, owed := g.Needs(c.tool, c.input, c.sub)
		if turn != c.turn || pct != c.pct || owed != c.owed {
			t.Errorf("%s: %v %v %v, want %v %v %v", c.name, turn, pct, owed, c.turn, c.pct, c.owed)
		}
	}
}

// The act gate's autorecall: an acting call with no recall in its turn is not refused: the gate says what to search and
// lets it pass; the turn's mark is an acting call BEFORE this one.
func TestActAutoRecall(t *testing.T) {
	g := gatesOf(t, "hook/gate/act", "on")
	agent := raw(`{"description":"deploy app conf","prompt":"copy the conf first","subagent_type":"general-purpose"}`)
	edit := raw(`{"file_path":"f","new_string":"two"}`)
	a := Use{Name: "Agent", Input: raw(`{"description":"one","subagent_type":"general-purpose"}`), ID: "t1"}
	b := Use{Name: "Edit", Input: edit, ID: "t2"}
	cur := Use{Name: "Agent", Input: agent, ID: "t1"}
	for _, c := range []struct {
		name string
		call CallIn
		want string
	}{
		{"the first acting call passes with the text to search", CallIn{Tool: "Agent", Input: agent, Turn: Turn{Prompt: "go"}, HasTurn: true, ToolUseID: "t1"}, "deploy app conf\ncopy the conf first"},
		{"the call itself in the transcript is not an earlier one", CallIn{Tool: "Agent", Input: agent, Turn: Turn{Prompt: "go", Uses: []Use{cur}}, HasTurn: true, ToolUseID: "t1"}, "deploy app conf\ncopy the conf first"},
		{"a later acting call is not searched again", CallIn{Tool: "Edit", Input: raw(`{"file_path":"a","new_string":"b"}`), Turn: Turn{Prompt: "go", Uses: []Use{cur}}, HasTurn: true, ToolUseID: "t2"}, ""},
		{"a Bash command", CallIn{Tool: "Bash", Input: bash("git commit -m 'fix the deploy'"), Turn: Turn{Prompt: "go"}, HasTurn: true}, "git commit -m 'fix the deploy'"},
		{"an edit: path and new text", CallIn{Tool: "Edit", Input: raw(`{"file_path":"a.go","old_string":"x","new_string":"y"}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, "a.go\ny"},
		{"a multi edit", CallIn{Tool: "MultiEdit", Input: raw(`{"file_path":"a.go","edits":[{"new_string":"y"},{"new_string":"z"}]}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, "a.go\ny\nz"},
		{"no known field: the input's JSON", CallIn{Tool: "NotebookEdit", Input: raw(`{"other":"p"}`), Turn: Turn{Prompt: "go"}, HasTurn: true}, `{"other":"p"}`},
		{"first of two parallel calls is searched", CallIn{Tool: a.Name, Input: a.Input, Turn: Turn{Prompt: "go", Uses: []Use{a, b}}, HasTurn: true, ToolUseID: "t1"}, "one"},
		{"second of two parallel calls is marked by the first", CallIn{Tool: b.Name, Input: b.Input, Turn: Turn{Prompt: "go", Uses: []Use{a, b}}, HasTurn: true, ToolUseID: "t2"}, ""},
		{"no id: no mark, searched", CallIn{Tool: b.Name, Input: b.Input, Turn: Turn{Prompt: "go", Uses: []Use{a, b}}, HasTurn: true}, "f\ntwo"},
		{"a call not in the transcript yet comes after it all", CallIn{Tool: "Write", Input: raw(`{"file_path":"g"}`), Turn: Turn{Prompt: "go", Uses: []Use{a, b}}, HasTurn: true, ToolUseID: "t3"}, ""},
		{"the limit as documented: a refused earlier call still marks the turn", CallIn{Tool: "Write", Input: raw(`{"file_path":"g"}`), Turn: Turn{Prompt: "go", Uses: []Use{{Name: "Edit", Input: raw(`{"file_path":"f"}`), ID: "t1"}}}, HasTurn: true, ToolUseID: "t2"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if d := g.PreToolUse(c.call); d.Deny != "" || d.Context != "" || d.Recall != c.want {
				t.Fatalf("got %+v, want recall %q", d, c.want)
			}
		})
	}
}

// The text is capped at MaxActionText bytes, each part cut to what is left, on a rune boundary.
func TestActionTextIsCappedOnARune(t *testing.T) {
	e := env{p: testPorts}
	big := strings.Repeat("é", MaxActionText) // 2 bytes a rune: twice the cap in one part
	capped, _ := json.Marshal(map[string]string{"file_path": "a.go", "content": big, "new_string": "late"})
	for _, c := range []struct {
		name   string
		tool   string
		input  json.RawMessage
		prefix string
		not    string
	}{
		{"parts", "Write", capped, "a.go\néé", "late"},
		{"the JSON fallback", "mcp__x__plan_write", raw(`{"plan_text":"` + big + `"}`), `{"plan_text":"é`, ""},
		{"no text at all is the tool's name", "Edit", nil, "Edit", ""},
	} {
		got := e.actionText(c.tool, c.input)
		if len(got) > MaxActionText || !utf8.ValidString(got) || !strings.HasPrefix(got, c.prefix) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("%s: %d bytes, valid %v, got %q", c.name, len(got), utf8.ValidString(got), fmt.Sprint(got[:min(len(got), 12)]))
		}
	}
}

func TestLoosens(t *testing.T) {
	for _, c := range []struct {
		name  string
		in    LoosensIn
		input string
		want  bool
	}{
		{"set off, one segment", LoosensIn{Prefix: "hook/gate/", Segments: 1}, `{"set":{"hook/gate/act":"off"}}`, true},
		{"the global form", LoosensIn{Prefix: "hook/gate/", Segments: 1, GlobalPrefix: "global/"}, `{"set":{"global/hook/gate/act":" OFF "}}`, true},
		{"two segments", LoosensIn{Prefix: "hook/on/", Segments: 2}, `{"set":{"hook/on/pretool/x":"off"}}`, true},
		{"one segment where two are asked", LoosensIn{Prefix: "hook/on/", Segments: 2}, `{"set":{"hook/on/x":"off"}}`, false},
		{"a counter moves", LoosensIn{Prefix: "hook/gate/", Segments: 1}, `{"set":{"hook/gate/act":"off"},"inc":{"c":1}}`, false},
		{"an empty write", LoosensIn{Prefix: "hook/gate/", Segments: 1}, `{}`, false},
		{"a delete outside the prefix", LoosensIn{Prefix: "hook/gate/", Segments: 1}, `{"del":["now/x"]}`, false},
		{"not a number value", LoosensIn{Prefix: "hook/gate/", Segments: 1}, `{"set":{"hook/gate/act":1}}`, false},
	} {
		in := c.in
		in.Tool, in.Input = "mcp__chatlog__kv_write", raw(c.input)
		if got := Loosens(in); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		in.Tool = "Edit"
		if Loosens(in) {
			t.Errorf("%s: a tool that is not a kv_write", c.name)
		}
	}
}

func TestRecalled(t *testing.T) {
	rx := regexp.MustCompile(`^mcp__chatlog__kv_search$`)
	for _, c := range []struct {
		name string
		turn Turn
		want bool
	}{
		{"a recall tool", Turn{Uses: []Use{use("mcp__chatlog__kv_search", `{}`)}}, true},
		{"a scout agent", Turn{Uses: []Use{use("Task", `{"subagent_type":"helper"}`)}}, true},
		{"another agent", Turn{Uses: []Use{use("Agent", `{"subagent_type":"other"}`)}}, false},
		{"nothing", Turn{}, false},
	} {
		if got := Recalled(RecalledIn{Turn: c.turn, Recall: rx, Scouts: []string{"helper"}}); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
