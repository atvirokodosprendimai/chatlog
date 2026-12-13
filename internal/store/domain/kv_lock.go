// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// KvDelPlanIn is one write's dels (as the caller wrote them) and the keys it sets or counts, in the resolved Project.
type KvDelPlanIn struct {
	Project string
	Del     []string
	Set     map[string]string
	Incs    []string
}

// KvDelPlanOut is what the same write deletes (Gone) and what it makes live (Adds: its value for a set, "" for a count),
// both by the scope key (KvScopeKey).
type KvDelPlanOut struct {
	Gone map[string]bool
	Adds map[string]string
}

// KvDelPlan names what one write deletes and what it makes live, so the held check sees the keys as they stand after it.
func KvDelPlan(in KvDelPlanIn) KvDelPlanOut {
	out := KvDelPlanOut{Gone: map[string]bool{}, Adds: map[string]string{}}
	for _, k := range in.Del {
		out.Gone[scopeKey(in.Project, k)] = true
	}
	for _, k := range in.Incs {
		out.Adds[scopeKey(in.Project, k)] = ""
	}
	for k, v := range in.Set {
		out.Adds[scopeKey(in.Project, k)] = v
	}
	return out
}

// KvChildrenIn is the live keys strictly under a deleted key as stored (Rows, in the column Col), what the write deletes
// (Gone) and makes live (Adds), and whether the deleted key was written with global/.
type KvChildrenIn struct {
	Stored string
	Col    string
	Global bool
	Rows   []string
	Gone   map[string]bool
	Adds   map[string]string
}

// KvChildrenOut is why the key is held, "" when no live key is left under it after the write.
type KvChildrenOut struct{ Why string }

// KvChildren names the live keys strictly under Stored after the write: the stored ones it does not delete and the ones
// it sets or counts; up to 3, sorted, spelled with global/ when the deleted key was, then the count past 3.
func KvChildren(in KvChildrenIn) KvChildrenOut {
	seen := map[string]bool{}
	for _, c := range in.Rows {
		if !in.Gone[in.Col+"\x00"+c] {
			seen[c] = true
		}
	}
	for a := range in.Adds {
		if c, ok := strings.CutPrefix(a, in.Col+"\x00"); ok && strings.HasPrefix(c, in.Stored+"/") {
			seen[c] = true
		}
	}
	if len(seen) == 0 {
		return KvChildrenOut{}
	}
	left := slices.Sorted(maps.Keys(seen))
	if in.Global {
		for i := range left {
			left[i] = KvGlobalPrefix + left[i]
		}
	}
	names := strings.Join(left[:min(3, len(left))], ", ")
	if len(left) > 3 {
		names += fmt.Sprintf(", ... (%d in all)", len(left))
	}
	return KvChildrenOut{Why: fmt.Sprintf("it heads %d live key(s) left after this write: %s; delete them in the same write or first, or keep it", len(left), names)}
}
