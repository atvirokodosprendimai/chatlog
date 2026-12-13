// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package system

// The roles and texts of the store part (see parts.go): a row a part needs beyond coreRoles goes here.
var (
	storeRoles []Role
	storeTexts = []Text{
		{Name: "link-advice", Default: "Link few and exact: 2-3 links per note, each one a recall would follow (a problem: problem_of + solved_by; a decision: decided_by + applies_to)."},
	}
)
