// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package chatlog

import (
	"os"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/playbook"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The rule has one source; the documents that lead with it must carry it as it is.
func TestDocsLeadWithTheRule(t *testing.T) {
	for _, f := range []string{"README.md", "INSTALL.md", "docs/playbook.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), strings.TrimRight(playbook.Rule, "\n")) {
			t.Errorf("%s does not carry the rule as playbook.Rule has it", f)
		}
		if f != "docs/playbook.md" && !strings.Contains(string(b), "docs/playbook.md") {
			t.Errorf("%s does not point at docs/playbook.md", f)
		}
	}
}

// The link kinds have one list (store.KVPredicateTable); the documents that name them must name every one as a link kind
// (in backticks: a bare word like uses or docs is in any prose), with its inverse where they list inverses (kv-walk.md,
// as "name inverse"), so a kind added to the list cannot be missing from what a session reads.
func TestEveryPredicateIsNamedInTheDocs(t *testing.T) {
	for _, f := range []string{"docs/playbook.md", "internal/playbook/skill.md", "docs/kv-walk.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range store.KVPredicateTable {
			if f != "docs/kv-walk.md" && !strings.Contains(string(b), "`"+p.Name+"`") {
				t.Errorf("%s does not name the link kind `%s`", f, p.Name)
			}
			if f == "docs/kv-walk.md" && !strings.Contains(string(b), p.Name+" "+p.Inverse) {
				t.Errorf("%s does not name the inverse of %s (%s)", f, p.Name, p.Inverse)
			}
		}
	}
}
