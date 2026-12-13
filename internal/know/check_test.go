// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"encoding/json"
	"testing"
)

func use(name, input string) Use { return Use{Name: name, Input: json.RawMessage(input)} }

func bash(cmd string) Use {
	b, _ := json.Marshal(map[string]string{"command": cmd})
	return Use{Name: "Bash", Input: b}
}

// checkTexts are made-up words for the two built-in misses, which are off while their texts are "" (the default).
func checkTexts(t *testing.T) Shelves {
	return Shelves{roles(t, "text/check-unwritten", "changed {tools} unwritten", "text/check-unrecalled", "short prompt unrecalled")}
}

// The logic of the audit is tested in internal/know/domain; this is the shell: the misses told in the roles' texts.
func TestBuiltInChecksNeedNoNotes(t *testing.T) {
	if got := checkTexts(t).Audit(Turn{Prompt: "a long enough prompt to be about something", Uses: []Use{use("Edit", `{}`)}}, Rules{}); len(got) != 1 {
		t.Errorf("%v", got)
	}
}
