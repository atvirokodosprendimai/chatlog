// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Checks audit the last turn when it ends. They never block: what a turn missed is printed at the next prompt.
//
// Built in, because chatlog owns these tools: a state change with no kv_write, a short prompt answered without a recall;
// the shell says each in the words of its text (check-unwritten, check-unrecalled), and not at all while that text is "".
// The user's own checks are notes: <hooks>check/rule/<n> = "TOOLRX :: INRX :: message" says "a call like this is a miss".
var (
	// builtinSkip are prompts that are not the person's: the harness speaking.
	builtinSkip = []string{"<system-reminder>", "<task-notification>", "<command-message>", "<command-name>"}
	// builtinBare are answers that carry no subject to recall; <hooks>check/bare adds to them.
	builtinBare = []string{"ok", "okay", "yes", "no", "y", "n", "thanks", "continue"}
	// changeTools are the tools that change state by themselves; Cron* too. A shell command is a change only when a
	// <hooks>check/change/<n> pattern says so.
	changeTools = []string{"Edit", "Write", "MultiEdit", "NotebookEdit"}
	recallTools = []string{"chat_search", "kv_search", "kv_read"}
)

// UserRule is one <hooks>check/rule/<n>.
type UserRule struct {
	Tool, In *regexp.Regexp
	Msg      string
}

// Rules are the checks the notes add to the built-in ones.
type Rules struct {
	Skip   []string         // <hooks>check/skip/<n>: a prompt starting with it is not audited
	Change []*regexp.Regexp // <hooks>check/change/<n>: a Bash command like this changed state
	Bare   []string         // <hooks>check/bare: a comma list of answers that need no recall
	User   []UserRule
}

// ParseRulesIn is the check prefix (<hooks>check/) and the notes.
type ParseRulesIn struct {
	Check string
	Notes []Note
}

// ParseRulesOut is the rules the check notes add; Bad names the notes that do not read.
type ParseRulesOut struct {
	Rules Rules
	Bad   []string
}

// ParseRules reads the check notes under the check prefix (other keys are ignored).
func ParseRules(in ParseRulesIn) ParseRulesOut {
	var out ParseRulesOut
	check := in.Check
	ruleKey := regexp.MustCompile(`^` + regexp.QuoteMeta(check) + `rule/[^/]+$`)
	for _, e := range in.Notes {
		switch {
		case strings.HasPrefix(e.Key, check+"skip/"):
			out.Rules.Skip = append(out.Rules.Skip, e.Value)
		case strings.HasPrefix(e.Key, check+"change/"):
			if rx, err := InputRX(PatternIn{Src: e.Value}); err == nil {
				out.Rules.Change = append(out.Rules.Change, rx.RX)
			} else {
				out.Bad = append(out.Bad, e.Key)
			}
		case e.Key == check+"bare":
			for _, w := range strings.Split(e.Value, ",") {
				if w = normalize(w); w != "" {
					out.Rules.Bare = append(out.Rules.Bare, w)
				}
			}
		case ruleKey.MatchString(e.Key):
			parts := strings.SplitN(e.Value, " :: ", 3)
			if len(parts) != 3 {
				out.Bad = append(out.Bad, e.Key)
				continue
			}
			t, err1 := ToolRX(PatternIn{Src: strings.TrimSpace(parts[0])})
			i, err2 := InputRX(PatternIn{Src: strings.TrimSpace(parts[1])})
			if err1 != nil || err2 != nil || strings.TrimSpace(parts[2]) == "" {
				out.Bad = append(out.Bad, e.Key)
				continue
			}
			out.Rules.User = append(out.Rules.User, UserRule{t.RX, i.RX, strings.TrimSpace(parts[2])})
		}
	}
	return out
}

func normalize(s string) string { return strings.ToLower(strings.Trim(strings.TrimSpace(s), ".!?")) }

// tool is a tool's name without its MCP server prefix: mcp__chatlog__kv_write is kv_write.
func tool(name string) string {
	if i := strings.LastIndex(name, "__"); strings.HasPrefix(name, "mcp__") && i >= 0 {
		return name[i+2:]
	}
	return name
}

// ShortIn is a prompt.
type ShortIn struct{ Prompt string }

// ShortOut says whether the prompt is the kind that needs a recall before an answer.
type ShortOut struct{ Short bool }

// Short says whether a prompt is the kind that needs a recall before an answer: six words or fewer, or a smile.
func Short(in ShortIn) ShortOut {
	p := in.Prompt
	return ShortOut{Short: len(strings.Fields(p)) <= 6 || strings.Contains(p, ";)") || strings.Contains(p, ":D")}
}

// SkippedIn is the rules and a prompt.
type SkippedIn struct {
	Rules  Rules
	Prompt string
}

// SkippedOut says whether the prompt is not audited.
type SkippedOut struct{ Skipped bool }

// Skipped says whether a prompt is not the person's, or a <hooks>check/skip/<n> note says it is not audited.
func Skipped(in SkippedIn) SkippedOut {
	p := strings.TrimSpace(in.Prompt)
	return SkippedOut{Skipped: slices.ContainsFunc(slices.Concat(builtinSkip, in.Rules.Skip), func(pre string) bool { return pre != "" && strings.HasPrefix(p, pre) })}
}

// Skipped is the same answer as the func, for a caller that holds the rules.
func (r Rules) Skipped(prompt string) bool {
	return Skipped(SkippedIn{Rules: r, Prompt: prompt}).Skipped
}

// AuditIn is the last turn and the rules.
type AuditIn struct {
	Turn  Turn
	Rules Rules
}

// AuditOut is what the turn missed, as values the shell words: Unwritten is the changes with no kv_write ("Edit x2,
// Write x1", "" when there is none), Unrecalled says a short prompt was answered with tools and no recall, User is the
// lines of the user's own rules, in the order of the rules. All empty when the turn is clean or the prompt is not audited.
type AuditOut struct {
	Unwritten  string
	Unrecalled bool
	User       []string
}

// Audit decides what the turn missed.
func Audit(in AuditIn) AuditOut {
	var out AuditOut
	t, r := in.Turn, in.Rules
	p := strings.TrimSpace(t.Prompt)
	if r.Skipped(p) {
		return out
	}
	changed, wrote, recalled := map[string]int{}, false, false
	for _, u := range t.Uses {
		n := tool(u.Name)
		switch {
		case n == "kv_write":
			wrote = true
		case slices.Contains(recallTools, n):
			recalled = true
		case slices.Contains(changeTools, n) || strings.HasPrefix(n, "Cron"):
			changed[n]++
		case n == "Bash":
			text := ToolText(ToolTextIn{Tool: u.Name, Input: u.Input}).Text
			if slices.ContainsFunc(r.Change, func(rx *regexp.Regexp) bool { return rx.MatchString(text) }) {
				changed["Bash"]++
			}
		}
	}
	if len(changed) > 0 && !wrote {
		names := make([]string, 0, len(changed))
		for n, c := range changed {
			names = append(names, fmt.Sprintf("%s x%d", n, c))
		}
		slices.Sort(names)
		out.Unwritten = strings.Join(names, ", ")
	}
	bare := slices.Contains(slices.Concat(builtinBare, r.Bare), normalize(p))
	out.Unrecalled = Short(ShortIn{Prompt: p}).Short && !bare && len(t.Uses) > 0 && !recalled
	for _, ur := range r.User {
		n := 0
		for _, u := range t.Uses {
			if ur.Tool.MatchString(u.Name) && ur.In.MatchString(ToolText(ToolTextIn{Tool: u.Name, Input: u.Input}).Text) {
				n++
			}
		}
		if n > 1 {
			out.User = append(out.User, fmt.Sprintf("%s (%d calls)", ur.Msg, n))
		} else if n == 1 {
			out.User = append(out.User, ur.Msg)
		}
	}
	return out
}

// MissedIn is the lines a turn missed.
type MissedIn struct{ Miss []string }

// MissedOut is what the next prompt prints; "" when nothing was missed.
type MissedOut struct{ Text string }

// Missed is what the next prompt prints.
func Missed(in MissedIn) MissedOut {
	if len(in.Miss) == 0 {
		return MissedOut{}
	}
	return MissedOut{Text: "last turn missed: " + strings.Join(in.Miss, "; ")}
}
