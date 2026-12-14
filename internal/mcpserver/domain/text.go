// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "strings"

// UsesLineIn is the projects a read also read (the ones the reading project uses) and the names of the note that name
// no project.
type UsesLineIn struct{ Uses, Unknown []string }

// UsesLineOut is the line that comes before the JSON of such an answer.
type UsesLineOut struct{ Line string }

// UsesLine is `uses: [A, C]`, and when names of the note name no project the line goes on ` unknown: [billng]` (with
// `uses: []` when none resolved).
func UsesLine(in UsesLineIn) UsesLineOut {
	line := "uses: [" + strings.Join(in.Uses, ", ") + "]"
	if len(in.Unknown) > 0 {
		line += " unknown: [" + strings.Join(in.Unknown, ", ") + "]"
	}
	return UsesLineOut{Line: line}
}

// StaleRuleIn is the role values kv_read's stale rule is told from: the stale prefixes, the age they go old at and the
// record prefixes that never do.
type StaleRuleIn struct {
	Stale      []string
	StaleAfter string
	Records    []string
}

// StaleRuleOut is the words of the rule.
type StaleRuleOut struct{ Text string }

// StaleRule says when kv_read marks a key stale.
func StaleRule(in StaleRuleIn) StaleRuleOut {
	if len(in.Stale) == 0 {
		return StaleRuleOut{Text: "a past expires_at (a note goes stale only when it carries an expiry)"}
	}
	s := "a past expires_at, or a key under " + strings.Join(in.Stale, ", ") + " over " + in.StaleAfter
	if len(in.Records) > 0 {
		s += " (" + strings.Join(in.Records, ", ") + " never)"
	}
	return StaleRuleOut{Text: s}
}

// ByMeaningIn is the values a link's by may hold (the owner, the session, a source), the separator and what each
// means, in that order.
type ByMeaningIn struct {
	By       []string
	Sep      string
	Meanings []string
}

// ByMeaningOut is the words: each by value with its meaning.
type ByMeaningOut struct{ Text string }

// ByMeaning says what each value of a link's by means, in the order of the list the store accepts; a meaning with no
// value left is dropped.
func ByMeaning(in ByMeaningIn) ByMeaningOut {
	parts := make([]string, 0, len(in.Meanings))
	for i, m := range in.Meanings {
		if i < len(in.By) {
			parts = append(parts, in.By[i]+" "+m)
		}
	}
	return ByMeaningOut{Text: strings.Join(parts, in.Sep)}
}
