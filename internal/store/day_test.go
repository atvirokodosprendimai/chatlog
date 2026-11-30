// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestWindowReadsTheExchangesOfASpanOldestFirstWithTheirText(t *testing.T) {
	ctx, s := context.Background(), open(t)
	day := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	for _, r := range []Row{
		{UUID: "late", Time: day.Add(24*time.Hour - time.Second), Project: "webshop", PKey: keyA},
		{UUID: "early", Time: day, Project: "billing"},
		{UUID: "before", Time: day.Add(-time.Second), Project: "webshop", PKey: keyA},
		{UUID: "next", Time: day.Add(24 * time.Hour), Project: "webshop", PKey: keyA},
		{UUID: "noon", Time: day.Add(12 * time.Hour), Project: "webshop", PKey: keyA},
	} {
		r.Session, r.Source, r.End, r.Words, r.Answer, r.Sha, r.Text = "s", "f", r.Time, "w "+r.UUID, "a", r.UUID, "text "+r.UUID
		if err := s.Apply(ctx, "f-"+r.UUID, []Row{r}, Cursor{}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(project string) ([]string, WindowOut) {
		t.Helper()
		var got []string
		out, err := s.Window(ctx, WindowIn{Since: day, Until: day.Add(24 * time.Hour), Project: project, Each: func(r Row) error {
			got = append(got, r.UUID+": "+r.Text)
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		return got, out
	}
	got, out := read("")
	if want := []string{"early: text early", "noon: text noon", "late: text late"}; !slices.Equal(got, want) || out.Rows != 3 {
		t.Fatalf("all projects, [since, until), oldest first: %v (rows %d), want %v", got, out.Rows, want)
	}
	if all, _ := read(AllProjects); !slices.Equal(all, got) {
		t.Fatalf(`"*" is every project: %v`, all)
	}
	if got, _ := read(keyA); !slices.Equal(got, []string{"noon: text noon", "late: text late"}) {
		t.Fatalf("one project by key: %v", got)
	}
	if got, _ := read("billing"); !slices.Equal(got, []string{"early: text early"}) {
		t.Fatalf("one project by the name its rows carry: %v", got)
	}
}
