// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package system

// partRoles and partTexts gather the rows each part of chatlog adds in its own file, so parts written side by side
// never edit one list. A part file appends in an init-free way: its var is named here.
var (
	partRoles = [][]Role{storeRoles, cmdRoles, hookRoles, wakeRoles}
	partTexts = [][]Text{storeTexts, cmdTexts, hookTexts, wakeTexts}
)
