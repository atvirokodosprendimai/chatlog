// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// HookTimeout is the seconds Claude Code gives one hook before it kills it; the hook's own budget is shorter.
const HookTimeout = 10

// SkillMarker is the line that says a SKILL.md is chatlog's own, so uninstall removes only that.
const SkillMarker = "<!-- written by chatlog install; chatlog install --uninstall removes it -->"

// MCPName is the server's name in mcpServers.
const MCPName = "chatlog"

// SkillFile is the SKILL.md written for a skill text: the text, then the marker on a line of its own.
func SkillFile(text string) string {
	return strings.TrimRight(text, "\n") + "\n\n" + SkillMarker + "\n"
}

// ours matches a hook command chatlog wrote, whatever the binary's directory: "<path>/chatlog hook <Event>".
var ours = regexp.MustCompile(`(^|[/'"\s])chatlog['"]? hook [A-Za-z]+\s*$`)

// IsOurs says whether a hook command is one of chatlog's.
func IsOurs(command string) bool { return ours.MatchString(command) }

var plainPath = regexp.MustCompile(`^[A-Za-z0-9_./+-]+$`)

// Command is the hook command for an event.
func Command(bin, event string) string { return shellQuote(bin) + " hook " + event }

func shellQuote(s string) string {
	if plainPath.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type handler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

// HooksIn is the settings object, the binary, whether to add, and the events chatlog hooks (those that name a tool
// carry the matcher "*").
type HooksIn struct {
	Settings   Object
	Bin        string
	Add        bool
	Events     []string
	ToolEvents []string
}

// HooksOut is the settings object after the merge and the line that says what changed.
type HooksOut struct {
	Settings Object
	Note     string
}

// MergeHooks takes chatlog's hook entries out of every event, then, when adding, appends one group per event of
// in.Events. Groups of other tools stay where they are; an event or "hooks" left empty by the removal goes too.
func MergeHooks(in HooksIn) (HooksOut, error) {
	settings := in.Settings
	hooks, err := settings.SubObject("hooks")
	if err != nil {
		return HooksOut{}, err
	}
	_, hadHooks := settings.Get("hooks")
	hadMembers := len(hooks) > 0
	removed := 0
	var emptied []string // events whose last entries were ours: those keys go; an event the user left empty stays
	for i := range hooks {
		ev := hooks[i].key
		var groups []json.RawMessage
		if err := json.Unmarshal(hooks[i].value, &groups); err != nil {
			return HooksOut{}, fmt.Errorf("hooks.%s is not a list: %w", ev, err)
		}
		n := 0
		kept := groups[:0]
		for _, g := range groups {
			g2, k, err := withoutOurs(g)
			if err != nil {
				return HooksOut{}, fmt.Errorf("hooks.%s: %w", ev, err)
			}
			n += k
			if g2 != nil {
				kept = append(kept, g2)
			}
		}
		if n == 0 {
			continue
		}
		removed += n
		if len(kept) == 0 {
			emptied = append(emptied, ev)
		}
		hooks[i].value = Raw(kept)
	}
	for _, k := range emptied {
		hooks.Del(k)
	}
	if in.Add {
		for _, ev := range in.Events {
			g := Object{}
			if slices.Contains(in.ToolEvents, ev) {
				g.Set("matcher", Raw("*"))
			}
			g.Set("hooks", Raw([]handler{{Type: "command", Command: Command(in.Bin, ev), Timeout: HookTimeout}}))
			var groups []json.RawMessage
			if v, ok := hooks.Get(ev); ok {
				json.Unmarshal(v, &groups) // parsed above
			}
			gb, _ := g.MarshalJSON()
			hooks.Set(ev, Raw(append(groups, gb)))
		}
	}
	switch {
	case len(hooks) > 0:
		settings.Set("hooks", Raw(hooks))
	case hadMembers || !hadHooks:
		settings.Del("hooks") // emptied by this removal, or never there
	}
	if in.Add {
		return HooksOut{settings, fmt.Sprintf("%d chatlog hooks set (%d old ones replaced)", len(in.Events), removed)}, nil
	}
	return HooksOut{settings, fmt.Sprintf("%d chatlog hooks removed", removed)}, nil
}

// withoutOurs returns a hook group without chatlog's handlers and how many it took out; nil when nothing is left.
// A group with none of ours comes back byte for byte.
func withoutOurs(g json.RawMessage) (json.RawMessage, int, error) {
	obj, err := ParseObject(g)
	if err != nil {
		return nil, 0, err
	}
	v, ok := obj.Get("hooks")
	if !ok {
		return g, 0, nil
	}
	var hs []json.RawMessage
	if err := json.Unmarshal(v, &hs); err != nil {
		return nil, 0, fmt.Errorf("a group's hooks is not a list: %w", err)
	}
	kept := hs[:0]
	for _, h := range hs {
		var x handler
		if json.Unmarshal(h, &x) == nil && IsOurs(x.Command) {
			continue
		}
		kept = append(kept, h)
	}
	n := len(hs) - len(kept)
	switch {
	case n == 0:
		return g, 0, nil
	case len(kept) == 0:
		return nil, n, nil
	}
	obj.Set("hooks", Raw(kept))
	b, _ := obj.MarshalJSON()
	return b, n, nil
}

type mcpEntry struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// MCPIn is the .claude.json object, the binary, and whether to add.
type MCPIn struct {
	Claude Object
	Bin    string
	Add    bool
}

// MCPOut is the .claude.json object after the merge and the line that says what changed.
type MCPOut struct {
	Claude Object
	Note   string
}

// MergeMCP sets or removes mcpServers.chatlog. Removal takes only an entry whose command is a chatlog binary.
func MergeMCP(in MCPIn) (MCPOut, error) {
	claude := in.Claude
	servers, err := claude.SubObject("mcpServers")
	if err != nil {
		return MCPOut{}, err
	}
	_, had := servers.Get(MCPName)
	note := ""
	if in.Add {
		servers.Set(MCPName, Raw(mcpEntry{Type: "stdio", Command: in.Bin, Args: []string{"mcp"}, Env: map[string]string{}}))
		note = "mcpServers.chatlog set to " + in.Bin + " mcp"
	} else if had {
		v, _ := servers.Get(MCPName)
		var e mcpEntry
		if json.Unmarshal(v, &e) != nil || path.Base(e.Command) != "chatlog" {
			return MCPOut{claude, "mcpServers.chatlog is not a chatlog binary: left as it is"}, nil
		}
		servers.Del(MCPName)
		note = "mcpServers.chatlog removed"
	} else {
		return MCPOut{claude, "no chatlog server to remove"}, nil
	}
	if len(servers) == 0 && (had || !in.Add) {
		claude.Del("mcpServers")
	} else {
		claude.Set("mcpServers", Raw(servers))
	}
	return MCPOut{claude, note}, nil
}

// CommandIn is the mcpServers object.
type CommandIn struct{ Servers Object }

// CommandOut is the command of mcpServers.chatlog; Found is false when the entry is absent or not an MCP entry.
type CommandOut struct {
	Command string
	Found   bool
}

// MCPCommand reads the binary mcpServers.chatlog runs.
func MCPCommand(in CommandIn) CommandOut {
	v, ok := in.Servers.Get(MCPName)
	var e mcpEntry
	if !ok || json.Unmarshal(v, &e) != nil {
		return CommandOut{}
	}
	return CommandOut{Command: e.Command, Found: true}
}

// BinaryIn is the hooks object and an event.
type BinaryIn struct {
	Hooks Object
	Event string
}

// BinaryOut is the binary chatlog's hook for the event runs, "" when the event has none of chatlog's hooks.
type BinaryOut struct{ Bin string }

// HookBinary reads the binary chatlog's hook for an event runs.
func HookBinary(in BinaryIn) BinaryOut {
	ev := in.Event
	v, _ := in.Hooks.Get(ev)
	var groups []struct {
		Hooks []handler `json:"hooks"`
	}
	json.Unmarshal(v, &groups)
	for _, g := range groups {
		for _, h := range g.Hooks {
			if IsOurs(h.Command) && strings.HasSuffix(h.Command, " hook "+ev) {
				bin := strings.TrimSuffix(h.Command, " hook "+ev)
				if strings.HasPrefix(bin, "'") {
					bin = strings.ReplaceAll(strings.Trim(bin, "'"), `'\''`, "'")
				}
				return BinaryOut{bin}
			}
		}
	}
	return BinaryOut{}
}
