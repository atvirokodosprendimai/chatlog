// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
)

// LinkedMax is the most linked notes a fired situation prints with their values.
const LinkedMax = 10

// LinkedCapIn is the keys linked to an object and the object's name.
type LinkedCapIn struct {
	Keys []string
	Obj  string
}

// LinkedCapOut is the keys to read (at most LinkedMax) and the line that counts the rest ("" when none are left).
type LinkedCapOut struct {
	Keys []string
	More string
}

// LinkedCap cuts the linked keys to LinkedMax and names the read that lists the rest.
func LinkedCap(in LinkedCapIn) LinkedCapOut {
	if len(in.Keys) <= LinkedMax {
		return LinkedCapOut{Keys: in.Keys}
	}
	return LinkedCapOut{
		Keys: in.Keys[:LinkedMax],
		More: fmt.Sprintf("\n(+%d more: kv_read linked_to %s)", len(in.Keys)-LinkedMax, in.Obj),
	}
}

// BadRulesIn is the notes of every kind that did not read, by key.
type BadRulesIn struct{ Bad []string }

// BadRulesOut is the line that names them; "" when every note read.
type BadRulesOut struct{ Line string }

// BadRules names the kv rules a prompt could not read.
func BadRules(in BadRulesIn) BadRulesOut {
	if len(in.Bad) == 0 {
		return BadRulesOut{}
	}
	return BadRulesOut{Line: "kv rules NOT read (a pattern Go's regexp rejects, or the wrong shape; fix or delete): " + strings.Join(in.Bad, " ")}
}
