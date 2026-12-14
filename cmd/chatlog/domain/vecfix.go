// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
)

// FixLineIn is what `chatlog doctor --fix` found for one kind.
type FixLineIn struct {
	Kind                             string
	Chromem, Chunks, Copied, Missing int64
}

// FixLineOut is the line printed for the kind (newline included).
type FixLineOut struct{ Line string }

// FixLine is the per-kind line of the copy.
func FixLine(in FixLineIn) FixLineOut {
	return FixLineOut{Line: fmt.Sprintf("%s: chromem %d, chunks %d, copied %d, missing %d\n", in.Kind, in.Chromem, in.Chunks, in.Copied, in.Missing)}
}

// FixVerdictIn is the copy's end for one kind: the copy's error text (CopyErr, "" when it ran to the end) and the
// chromem ids that have no row after it.
type FixVerdictIn struct {
	Kind    string
	CopyErr string
	HasErr  bool
	Missing int64
}

// FixVerdictOut is why the kind is not recorded as copied ("" when it is to be recorded).
type FixVerdictOut struct {
	Failed string
	Record bool
}

// FixVerdict decides whether a kind is recorded as copied: only when its copy ran to the end with nothing missing.
func FixVerdict(in FixVerdictIn) FixVerdictOut {
	switch {
	case in.HasErr:
		return FixVerdictOut{Failed: fmt.Sprintf("%s: %v", in.Kind, in.CopyErr)}
	case in.Missing > 0:
		return FixVerdictOut{Failed: fmt.Sprintf("%s: %d chromem vectors without a row after the copy", in.Kind, in.Missing)}
	}
	return FixVerdictOut{Record: true}
}

// FixRecordFailedIn is the error text of recording a kind as copied.
type FixRecordFailedIn struct{ Kind, Err string }

// FixRecordFailedOut is the failure to name.
type FixRecordFailedOut struct{ Failed string }

// FixRecordFailed names a kind whose copy worked but whose recording did not.
func FixRecordFailed(in FixRecordFailedIn) FixRecordFailedOut {
	return FixRecordFailedOut{Failed: fmt.Sprintf("%s: recording the copy: %v", in.Kind, in.Err)}
}

// FixSummaryIn is every failed kind's text, in order.
type FixSummaryIn struct{ Failed []string }

// FixSummaryOut is the error that ends a copy with failures ("" when there are none).
type FixSummaryOut struct{ Err string }

// FixSummary names every failed kind after the other kind had its turn.
func FixSummary(in FixSummaryIn) FixSummaryOut {
	if len(in.Failed) == 0 {
		return FixSummaryOut{}
	}
	return FixSummaryOut{Err: fmt.Sprintf("not recorded as copied, the server keeps reading their chromem directory: %s", strings.Join(in.Failed, "; "))}
}

// VecKind is one kind of the chunks table as doctor reads it: the vectors in its chromem directory (Have), whether
// the copy was recorded (Migrated) and with how many (Copied), and the rows in the table (Chunks).
type VecKind struct {
	Kind     string
	Have     int
	Copied   int64
	Migrated bool
	Chunks   int64
}

// VectorsVerdictIn is every kind, in report order.
type VectorsVerdictIn struct{ Kinds []VecKind }

// VectorsVerdictOut is the check's detail, or the warning that names each kind whose chromem directory holds vectors
// the server does not read from the table.
type VectorsVerdictOut struct{ Detail, Warn string }

// VectorsVerdict is the doctor check "vectors in SQLite": a kind is unmoved when its directory holds vectors and the
// copy was not recorded, or holds more than the copy counted.
func VectorsVerdict(in VectorsVerdictIn) VectorsVerdictOut {
	var unmoved, counts []string
	for _, k := range in.Kinds {
		switch {
		case k.Have > 0 && !k.Migrated:
			unmoved = append(unmoved, k.Kind)
		case k.Migrated && int64(k.Have) > k.Copied:
			unmoved = append(unmoved, fmt.Sprintf("%s: %d in its chromem directory, %d at the copy", k.Kind, k.Have, k.Copied))
		}
		counts = append(counts, fmt.Sprintf("%s %d", k.Kind, k.Chunks))
	}
	if len(unmoved) > 0 {
		return VectorsVerdictOut{Warn: fmt.Sprintf("vectors not in SQLite: run chatlog doctor --fix (%s)", strings.Join(unmoved, "; "))}
	}
	return VectorsVerdictOut{Detail: strings.Join(counts, ", ") + " in chunks"}
}
