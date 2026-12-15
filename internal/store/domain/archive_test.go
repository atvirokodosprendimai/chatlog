// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"testing"
)

func TestArchiveWhy(t *testing.T) {
	const needs = "restoring an archived row needs a why: what you checked that says it still holds"
	for _, c := range []struct {
		name string
		in   ArchiveWhyIn
		want ArchiveWhyOut
	}{
		{"archiving needs no why", ArchiveWhyIn{Archived: true}, ArchiveWhyOut{}},
		{"restoring without a why", ArchiveWhyIn{}, ArchiveWhyOut{Err: needs}},
		{"restoring with spaces only", ArchiveWhyIn{Why: " \n "}, ArchiveWhyOut{Err: needs}},
		{"the why is trimmed", ArchiveWhyIn{Why: " checked "}, ArchiveWhyOut{Why: "checked"}},
		{"500 bytes", ArchiveWhyIn{Why: strings.Repeat("w", 500)}, ArchiveWhyOut{Why: strings.Repeat("w", 500)}},
		{"501 bytes", ArchiveWhyIn{Why: strings.Repeat("w", 501), Archived: true}, ArchiveWhyOut{Why: strings.Repeat("w", 501), Err: "why: at most 500 bytes"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ArchiveWhy(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestArchiveLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ArchiveLineIn
		want ArchiveLineOut
	}{
		{"whitespace runs are one space", ArchiveLineIn{Text: "a  b\n\tc "}, ArchiveLineOut{Line: "a b c"}},
		{"160 bytes stay", ArchiveLineIn{Text: strings.Repeat("x", 160)}, ArchiveLineOut{Line: strings.Repeat("x", 160)}},
		{"past 160 bytes is cut with an ellipsis", ArchiveLineIn{Text: strings.Repeat("x", 200)}, ArchiveLineOut{Line: strings.Repeat("x", 160) + "…"}},
		{"a character cut in half is dropped", ArchiveLineIn{Text: strings.Repeat("x", 159) + "éé"}, ArchiveLineOut{Line: strings.Repeat("x", 159) + "…"}},
		{"empty", ArchiveLineIn{}, ArchiveLineOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ArchiveLine(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
