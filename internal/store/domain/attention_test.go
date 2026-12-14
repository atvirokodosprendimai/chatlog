// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

func TestAttentionPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AttentionPlanIn
		want AttentionPlanOut
	}{
		{"no limit, no marks: no tool row", AttentionPlanIn{}, AttentionPlanOut{Limit: 2000, Conds: []string{"0"}}},
		{"a negative limit is the default", AttentionPlanIn{Limit: -1}, AttentionPlanOut{Limit: 2000, Conds: []string{"0"}}},
		{"a limit as given", AttentionPlanIn{Limit: 50}, AttentionPlanOut{Limit: 50, Conds: []string{"0"}}},
		{"a mark is as long as its characters, not its bytes", AttentionPlanIn{Limit: 5, Marks: []string{"ERR", "é!"}},
			AttentionPlanOut{Limit: 5, Conds: []string{"0", "substr(output, 1, 3)=?", "substr(output, 1, 2)=?"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := AttentionPlan(c.in)
			if got.Limit != c.want.Limit || !slices.Equal(got.Conds, c.want.Conds) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
