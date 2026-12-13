// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// instructionsIn is what `chatlog instructions` prints from: the roles (its texts and the role values they name) and
// the core rules every session follows.
type instructionsIn struct {
	Roles system.Roles
	Core  string
}

// instructionsOut is the text printed.
type instructionsOut struct {
	Text string
}

// instructionTexts are the texts `chatlog instructions` prints, in order; the core rules come after the first.
var instructionTexts = []string{"instructions-intro", "instructions-notes", "instructions-recall", "instructions-hooks"}

// instructionsText fills each text with the roles it names and joins them with the core rules, a blank line between
// each part and one newline at the end.
func instructionsText(in instructionsIn) instructionsOut {
	r := in.Roles
	vars := map[string]string{
		"cursor": r.Prefix("cursor"), "hooks": r.Prefix("hooks"), "situations": r.Prefix("situations"), "wake": r.Prefix("wake"),
		"stale": listOrNone(r.List("stale")), "stale_after": r.Value("stale_after"), "lasting": listOrNone(r.List("lasting")),
	}
	var parts []string
	for i, name := range instructionTexts {
		parts = append(parts, strings.TrimRight(r.Text(name, vars), "\n"))
		if i == 0 {
			parts = append(parts, strings.TrimRight(in.Core, "\n"))
		}
	}
	return instructionsOut{Text: strings.Join(parts, "\n\n") + "\n"}
}

// listOrNone is a list role's members as one line, "none set" when it holds none.
func listOrNone(l []string) string {
	if len(l) == 0 {
		return "none set"
	}
	return strings.Join(l, " ")
}
