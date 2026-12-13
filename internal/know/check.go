// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"github.com/atvirokodosprendimai/chatlog/internal/know/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Checks audit the last turn when it ends. They never block: what a turn missed is printed at the next prompt.
//
// Built in, because chatlog owns these tools: a state change with no kv_write, a short prompt answered without a recall;
// each is reported in the words of its text (check-unwritten, check-unrecalled), and not at all while that text is "".
// The user's own checks are notes: <hooks>check/rule/<n> = "TOOLRX :: INRX :: message" says "a call like this is a miss".
// What is a miss is decided by the pure T in internal/know/domain; the words are the roles' texts, told here.

// UserRule is one <hooks>check/rule/<n>.
type UserRule = domain.UserRule

// Rules are the checks the notes add to the built-in ones.
type Rules = domain.Rules

// ParseRules reads the check notes under Check() (other keys are ignored); bad names those that do not read.
func (s Shelves) ParseRules(kvs []store.KV) (r Rules, bad []string) {
	out := domain.ParseRules(domain.ParseRulesIn{Check: s.Check(), Notes: notesOf(kvs)})
	return out.Rules, out.Bad
}

// Short says whether a prompt is the kind that needs a recall before an answer: six words or fewer, or a smile.
func Short(prompt string) bool { return domain.Short(domain.ShortIn{Prompt: prompt}).Short }

// Audit returns what the turn missed, one line each; none when it is clean or when the prompt is not audited.
func (s Shelves) Audit(t Turn, r Rules) []string {
	out := domain.Audit(domain.AuditIn{Turn: t, Rules: r})
	var miss []string
	if out.Unwritten != "" {
		if line := s.Roles.Text("check-unwritten", map[string]string{"tools": out.Unwritten}); line != "" {
			miss = append(miss, line)
		}
	}
	if out.Unrecalled {
		if line := s.Roles.Text("check-unrecalled", nil); line != "" {
			miss = append(miss, line)
		}
	}
	return append(miss, out.User...)
}

// Missed is what the next prompt prints.
func Missed(miss []string) string { return domain.Missed(domain.MissedIn{Miss: miss}).Text }
