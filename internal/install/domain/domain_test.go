// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func obj(t *testing.T, s string) Object {
	t.Helper()
	o, err := ParseObject([]byte(s))
	if err != nil {
		t.Fatalf("fixture %q: %v", s, err)
	}
	return o
}

func compact(t *testing.T, o Object) string {
	t.Helper()
	b, err := o.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestSkillFile: the skill text the caller passes, then the marker that makes the file chatlog's own; the text's own
// trailing newlines do not pile up.
func TestSkillFile(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"# made up\nbody", "# made up\nbody\n\n" + SkillMarker + "\n"},
		{"# made up\n\n\n", "# made up\n\n" + SkillMarker + "\n"},
		{"", "\n\n" + SkillMarker + "\n"},
	} {
		if got := SkillFile(c.in); got != c.want {
			t.Errorf("SkillFile(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestIsOurs(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want bool
	}{
		{"plain path", "/usr/bin/chatlog hook Stop", true},
		{"bare name", "chatlog hook Stop", true},
		{"quoted path", "'/my dir/chatlog' hook Stop", true},
		{"another tool", "other.sh --flag", false},
		{"another binary of a similar name", "/usr/bin/notchatlog hook Stop", false},
		{"not a hook call", "/usr/bin/chatlog mcp", false},
		{"trailing text after the event", "/usr/bin/chatlog hook Stop now", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := IsOurs(c.in); got != c.want {
				t.Errorf("IsOurs(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestCommand(t *testing.T) {
	for _, c := range []struct{ name, bin, event, want string }{
		{"plain path", "/usr/bin/chatlog", "Stop", "/usr/bin/chatlog hook Stop"},
		{"a space is quoted", "/my dir/chatlog", "Stop", "'/my dir/chatlog' hook Stop"},
		{"a quote is escaped", "/it's/chatlog", "Stop", `'/it'\''s/chatlog' hook Stop`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Command(c.bin, c.event); got != c.want {
				t.Errorf("Command = %q, want %q", got, c.want)
			}
		})
	}
}

func TestParseObject(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"empty input is an empty object", "", "{}", false},
		{"blank input is an empty object", " \n\t", "{}", false},
		{"keys keep their order", `{"b": 1, "a": {"x": [1, 2]}}`, `{"b":1,"a":{"x": [1, 2]}}`, false},
		{"an array is not an object", `[1]`, "", true},
		{"text after the object", `{"a":1} x`, "", true},
		{"broken json", `{"a":`, "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, err := ParseObject([]byte(c.in))
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if err == nil {
				if got := compact(t, o); got != c.want {
					t.Errorf("got %s, want %s", got, c.want)
				}
			}
		})
	}
}

func TestPretty(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"empty object", `{}`, "{}\n"},
		{"two-space indent, html left alone", `{"a":"<&>","b":[1]}`, "{\n  \"a\": \"<&>\",\n  \"b\": [\n    1\n  ]\n}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Pretty(obj(t, c.in))
			if err != nil || string(got) != c.want {
				t.Errorf("Pretty = %q, %v, want %q", got, err, c.want)
			}
		})
	}
}

const (
	ourStop    = `{"type":"command","command":"/x/chatlog hook Stop","timeout":10}`
	ourPre     = `{"type":"command","command":"/x/chatlog hook PreToolUse","timeout":10}`
	otherEntry = `{"type":"command","command":"other.sh"}`
)

func TestMergeHooks(t *testing.T) {
	for _, c := range []struct {
		name     string
		settings string
		add      bool
		want     string
		wantNote string
		wantErr  bool
	}{
		{
			name:     "add into an empty object: a group per event, the matcher only on tool events",
			settings: `{}`,
			add:      true,
			want:     `{"hooks":{"Stop":[{"hooks":[` + ourStop + `]}],"PreToolUse":[{"matcher":"*","hooks":[` + ourPre + `]}]}}`,
			wantNote: "2 chatlog hooks set (0 old ones replaced)",
		},
		{
			name:     "add keeps another tool's group and appends ours after it",
			settings: `{"hooks":{"Stop":[{"hooks":[` + otherEntry + `]}]}}`,
			add:      true,
			want:     `{"hooks":{"Stop":[{"hooks":[` + otherEntry + `]},{"hooks":[` + ourStop + `]}],"PreToolUse":[{"matcher":"*","hooks":[` + ourPre + `]}]}}`,
			wantNote: "2 chatlog hooks set (0 old ones replaced)",
		},
		{
			name:     "add over an old install replaces it",
			settings: `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/old/chatlog hook Stop"}]}]}}`,
			add:      true,
			want:     `{"hooks":{"Stop":[{"hooks":[` + ourStop + `]}],"PreToolUse":[{"matcher":"*","hooks":[` + ourPre + `]}]}}`,
			wantNote: "2 chatlog hooks set (1 old ones replaced)",
		},
		{
			name: "remove takes our handler out of a shared group and drops an event left empty",
			settings: `{"theme":"dark","hooks":{"Stop":[{"hooks":[` + ourStop + `]}],` +
				`"PreToolUse":[{"matcher":"*","hooks":[` + ourPre + `,` + otherEntry + `]}]}}`,
			want:     `{"theme":"dark","hooks":{"PreToolUse":[{"matcher":"*","hooks":[` + otherEntry + `]}]}}`,
			wantNote: "2 chatlog hooks removed",
		},
		{
			name:     "remove of the last entry drops hooks",
			settings: `{"hooks":{"Stop":[{"hooks":[` + ourStop + `]}]},"a":1}`,
			want:     `{"a":1}`,
			wantNote: "1 chatlog hooks removed",
		},
		{
			name:     "remove leaves an empty hooks the user wrote",
			settings: `{"hooks":{}}`,
			want:     `{"hooks":{}}`,
			wantNote: "0 chatlog hooks removed",
		},
		{
			name:     "remove with no hooks key adds none",
			settings: `{"a":1}`,
			want:     `{"a":1}`,
			wantNote: "0 chatlog hooks removed",
		},
		{name: "hooks is not an object", settings: `{"hooks":[]}`, wantErr: true},
		{name: "an event is not a list", settings: `{"hooks":{"Stop":"x"}}`, wantErr: true},
		{name: "a group is not an object", settings: `{"hooks":{"Stop":[1]}}`, wantErr: true},
		{name: "a group's hooks is not a list", settings: `{"hooks":{"Stop":[{"hooks":"x"}]}}`, wantErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := MergeHooks(HooksIn{
				Settings:   obj(t, c.settings),
				Bin:        "/x/chatlog",
				Add:        c.add,
				Events:     []string{"Stop", "PreToolUse"},
				ToolEvents: []string{"PreToolUse"},
			})
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if got := compact(t, out.Settings); got != c.want {
				t.Errorf("settings\n got %s\nwant %s", got, c.want)
			}
			if out.Note != c.wantNote {
				t.Errorf("note = %q, want %q", out.Note, c.wantNote)
			}
		})
	}
}

func TestMergeMCP(t *testing.T) {
	const ours = `{"type":"stdio","command":"/x/chatlog","args":["mcp"],"env":{}}`
	for _, c := range []struct {
		name     string
		claude   string
		add      bool
		want     string
		wantNote string
		wantErr  bool
	}{
		{
			name:     "add into an empty object",
			claude:   `{}`,
			add:      true,
			want:     `{"mcpServers":{"chatlog":` + ours + `}}`,
			wantNote: "mcpServers.chatlog set to /x/chatlog mcp",
		},
		{
			name:     "add keeps another server and the key order",
			claude:   `{"mcpServers":{"other":{"command":"o"}},"z":1}`,
			add:      true,
			want:     `{"mcpServers":{"other":{"command":"o"},"chatlog":` + ours + `},"z":1}`,
			wantNote: "mcpServers.chatlog set to /x/chatlog mcp",
		},
		{
			name:     "add replaces an old entry where it stands",
			claude:   `{"mcpServers":{"chatlog":{"command":"/old/chatlog"},"other":{"command":"o"}}}`,
			add:      true,
			want:     `{"mcpServers":{"chatlog":` + ours + `,"other":{"command":"o"}}}`,
			wantNote: "mcpServers.chatlog set to /x/chatlog mcp",
		},
		{
			name:     "remove our entry and the emptied mcpServers",
			claude:   `{"mcpServers":{"chatlog":` + ours + `},"z":1}`,
			want:     `{"z":1}`,
			wantNote: "mcpServers.chatlog removed",
		},
		{
			name:     "remove keeps another server",
			claude:   `{"mcpServers":{"chatlog":` + ours + `,"other":{"command":"o"}}}`,
			want:     `{"mcpServers":{"other":{"command":"o"}}}`,
			wantNote: "mcpServers.chatlog removed",
		},
		{
			name:     "remove leaves an entry that is not a chatlog binary",
			claude:   `{"mcpServers":{"chatlog":{"command":"/x/other"}}}`,
			want:     `{"mcpServers":{"chatlog":{"command":"/x/other"}}}`,
			wantNote: "mcpServers.chatlog is not a chatlog binary: left as it is",
		},
		{
			name:     "remove with no entry",
			claude:   `{"z":1}`,
			want:     `{"z":1}`,
			wantNote: "no chatlog server to remove",
		},
		{name: "mcpServers is not an object", claude: `{"mcpServers":[]}`, wantErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := MergeMCP(MCPIn{Claude: obj(t, c.claude), Bin: "/x/chatlog", Add: c.add})
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if got := compact(t, out.Claude); got != c.want {
				t.Errorf("claude\n got %s\nwant %s", got, c.want)
			}
			if out.Note != c.wantNote {
				t.Errorf("note = %q, want %q", out.Note, c.wantNote)
			}
		})
	}
}

func TestMCPCommand(t *testing.T) {
	for _, c := range []struct {
		name    string
		servers string
		want    CommandOut
	}{
		{"our entry", `{"chatlog":{"command":"/x/chatlog"}}`, CommandOut{"/x/chatlog", true}},
		{"no entry", `{"other":{"command":"o"}}`, CommandOut{}},
		{"not an entry", `{"chatlog":"x"}`, CommandOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MCPCommand(CommandIn{Servers: obj(t, c.servers)}); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestHookBinary(t *testing.T) {
	for _, c := range []struct {
		name  string
		hooks string
		event string
		want  string
	}{
		{"plain path", `{"Stop":[{"hooks":[{"command":"/x/chatlog hook Stop"}]}]}`, "Stop", "/x/chatlog"},
		{"quoted path is unquoted", `{"Stop":[{"hooks":[{"command":"'/my dir/chatlog' hook Stop"}]}]}`, "Stop", "/my dir/chatlog"},
		{"quote inside is unescaped", `{"Stop":[{"hooks":[{"command":"'/it'\\''s/chatlog' hook Stop"}]}]}`, "Stop", "/it's/chatlog"},
		{"another tool's hook", `{"Stop":[{"hooks":[{"command":"other.sh"}]}]}`, "Stop", ""},
		{"ours for another event", `{"Stop":[{"hooks":[{"command":"/x/chatlog hook Start"}]}]}`, "Stop", ""},
		{"event absent", `{"Start":[{"hooks":[{"command":"/x/chatlog hook Start"}]}]}`, "Stop", ""},
		{"second group", `{"Stop":[{"hooks":[{"command":"other.sh"}]},{"hooks":[{"command":"/x/chatlog hook Stop"}]}]}`, "Stop", "/x/chatlog"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := HookBinary(BinaryIn{Hooks: obj(t, c.hooks), Event: c.event}).Bin; got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
