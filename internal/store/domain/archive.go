// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "strings"

// ArchiveWhyMax is how many bytes the why of a restore may have.
const ArchiveWhyMax = 500

// ArchiveWhyIn is the why given with an archive or a restore.
type ArchiveWhyIn struct {
	Why      string
	Archived bool // the row is being archived, not restored
}

// ArchiveWhyOut is the why trimmed and the refusal text, "" when it is fine.
type ArchiveWhyOut struct{ Why, Err string }

// ArchiveWhy trims the why and refuses a restore without one, and one over ArchiveWhyMax bytes.
func ArchiveWhy(in ArchiveWhyIn) ArchiveWhyOut {
	why := strings.TrimSpace(in.Why)
	switch {
	case !in.Archived && why == "":
		return ArchiveWhyOut{Why: why, Err: "restoring an archived row needs a why: what you checked that says it still holds"}
	case len(why) > ArchiveWhyMax:
		return ArchiveWhyOut{Why: why, Err: "why: at most 500 bytes"}
	}
	return ArchiveWhyOut{Why: why}
}

// ArchiveLineIn is the text of a neighbour row.
type ArchiveLineIn struct{ Text string }

// ArchiveLineOut is the text as one line of at most 160 bytes and an ellipsis.
type ArchiveLineOut struct{ Line string }

// ArchiveLine makes a row's words and answer one short line: whitespace runs one space, cut at 160 bytes on a character edge.
func ArchiveLine(in ArchiveLineIn) ArchiveLineOut {
	s := strings.Join(strings.Fields(in.Text), " ")
	if len(s) > 160 {
		s = strings.ToValidUTF8(s[:160], "") + "…"
	}
	return ArchiveLineOut{Line: s}
}
