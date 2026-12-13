// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"fmt"
	"maps"
	"slices"
)

// A caller's own default project may be a plain word no alias, key or path names yet (an agent's CHATLOG_PROJECT): the
// store accepts it and the project is born with the first note written there. A typo in that word would file notes under
// a new name in silence, so the write that creates the project says so, once. The facts come from the write's own
// transaction; this part only decides.

// newProjectIn is what a write knows about its project.
type newProjectIn struct {
	Name        projectName // the project as the caller wrote it
	KnownBefore bool        // an alias, a note or an exchange had the resolved key before this write's transaction
	Lands       bool        // the write puts at least one row in that project (not only global/ keys)
}

type newProjectOut struct{ Warning string }

// newProjectWarning warns when a plain word that nothing knew becomes a project by this write: an alias, a sha, a short
// sha, a path or a path: key never warns (their forms say what they are), nor a write that lands nothing there.
func newProjectWarning(in newProjectIn) newProjectOut {
	if in.Name.Form != formWord || in.KnownBefore || !in.Lands {
		return newProjectOut{}
	}
	return newProjectOut{Warning: fmt.Sprintf("new project %s: no alias, key or path knew it; created as this caller's own (chatlog project ls)", in.Name.Name)}
}

// landsIn says whether a write puts a row in the project itself: a set, del or inc key not under global/.
func landsIn(project string, set, del []string, inc map[string]int64) bool {
	for _, k := range slices.Concat(set, del, slices.Collect(maps.Keys(inc))) {
		if col, _ := scoped(project, k); col != "" {
			return true
		}
	}
	return false
}
