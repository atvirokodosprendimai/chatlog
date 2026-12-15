// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "fmt"

// AttentionDefaultRows is how many rows are read when the limit is not set.
const AttentionDefaultRows = 2000

// AttentionPlanIn is how many of a session's newest rows to read (<= 0: AttentionDefaultRows) and the marks a tool
// call's output must begin with to be read.
type AttentionPlanIn struct {
	Limit int
	Marks []string
}

// AttentionPlanOut is the limit to read and the conditions on the output, one per mark, any of which lets a tool row
// in; with no mark the only condition is "0": no tool row is read.
type AttentionPlanOut struct {
	Limit int
	Conds []string
}

// AttentionPlan decides which tool rows an attention read selects: each mark is matched on the first characters of the
// output, as many as the mark has.
func AttentionPlan(in AttentionPlanIn) AttentionPlanOut {
	out := AttentionPlanOut{Limit: in.Limit, Conds: []string{"0"}}
	if out.Limit <= 0 {
		out.Limit = AttentionDefaultRows
	}
	for _, m := range in.Marks {
		out.Conds = append(out.Conds, fmt.Sprintf("substr(output, 1, %d)=?", len([]rune(m))))
	}
	return out
}
