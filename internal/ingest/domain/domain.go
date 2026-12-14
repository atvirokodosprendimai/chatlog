// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the ingest: the decisions the shell makes between its ports (files, store, TEI).
// Over plain values it says which listed files count and in which order, where a file is read from, whether an exchange
// is kept, when an open exchange is quiet enough to be embedded and how a round of pending items is cut among workers.
// It reads no file, store, clock or network; the shell stats the files, reads the cursor and the time, and hands them in.
package domain

import (
	"slices"
	"time"
)

// KeepIn is the Since bound of an ingest and the time of one exchange.
type KeepIn struct {
	Since, Time time.Time
}

// KeepOut says whether the exchange is stored.
type KeepOut struct{ Keep bool }

// Keep keeps an exchange when there is no bound, or the exchange has no time, or it is not older than the bound.
func Keep(in KeepIn) KeepOut {
	return KeepOut{Keep: in.Since.IsZero() || in.Time.IsZero() || !in.Time.Before(in.Since)}
}

// Cursor is where a source was read to: Offset is where the next read starts, ReadTo how far the file was seen.
type Cursor struct{ Offset, ReadTo int64 }

// Action is what a read of a file does.
type Action int

const (
	// Read reads the file from the cursor of the plan.
	Read Action = iota
	// Unchanged leaves the file: it has not grown since it was read.
	Unchanged
	// Behind leaves the file for a later, unbounded read: it has more to read than the caller reads.
	Behind
)

// PlanIn is the size of a file now, the cursor stored for it and the most a caller reads (0 is no bound).
type PlanIn struct {
	Size      int64
	Cursor    Cursor
	MaxBehind int64
}

// PlanOut is what to do and the cursor to read from: a file that shrank is read again from its start.
type PlanOut struct {
	Action Action
	Cursor Cursor
}

// Plan decides the read of one file: unchanged when its size is where it was read to (and that was past the start),
// from the start when it shrank, behind when more than MaxBehind bytes lie past the cursor.
func Plan(in PlanIn) PlanOut {
	if in.Size == in.Cursor.ReadTo && in.Cursor.ReadTo > 0 {
		return PlanOut{Action: Unchanged, Cursor: in.Cursor}
	}
	cur := in.Cursor
	if in.Size < cur.ReadTo {
		cur = Cursor{}
	}
	if in.MaxBehind > 0 && in.Size-cur.Offset > in.MaxBehind {
		return PlanOut{Action: Behind, Cursor: cur}
	}
	return PlanOut{Action: Read, Cursor: cur}
}

// File is what a stat of a listed path told: the path, its modification time and whether it is a directory.
type File struct {
	Path string
	Mod  time.Time
	Dir  bool
}

// ListIn is the files the sources' patterns matched, in the order they matched, and the Since bound.
type ListIn struct {
	Files []File
	Since time.Time
}

// ListOut is the paths to read, newest first.
type ListOut struct{ Paths []string }

// List drops directories, files modified before Since and repeats of a path, and orders the rest newest first (files of
// one time stay in the order they matched): search is usable early.
func List(in ListIn) ListOut {
	var files []File
	seen := map[string]bool{}
	for _, f := range in.Files {
		if f.Dir || seen[f.Path] || f.Mod.Before(in.Since) {
			continue
		}
		seen[f.Path] = true
		files = append(files, f)
	}
	slices.SortStableFunc(files, func(a, b File) int { return b.Mod.Compare(a.Mod) })
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	return ListOut{Paths: paths}
}

// QuietIn is the time now, whether this round drains (takes the open exchanges too) and how long an exchange must have
// stopped growing.
type QuietIn struct {
	Now   time.Time
	Drain bool
	After time.Duration
}

// QuietOut is the cutoff: exchanges that changed after it are still open; the zero time takes every one.
type QuietOut struct{ Cutoff time.Time }

// Quiet is the cutoff of a round: none when it drains, else After before now.
func Quiet(in QuietIn) QuietOut {
	if in.Drain {
		return QuietOut{}
	}
	return QuietOut{Cutoff: in.Now.Add(-in.After)}
}

// SplitIn is the pending items of a round, the workers and the items one worker embeds at a time.
type SplitIn struct{ Items, Workers, Batch int }

// Span is the items Lo up to (not including) Hi.
type Span struct{ Lo, Hi int }

// SplitOut is one span per worker that has something to do.
type SplitOut struct{ Spans []Span }

// Split cuts the items among the workers, Batch each in order; a worker past the last item gets none.
func Split(in SplitIn) SplitOut {
	var out SplitOut
	for w := range in.Workers {
		lo := w * in.Batch
		if lo >= in.Items {
			break
		}
		out.Spans = append(out.Spans, Span{Lo: lo, Hi: min(lo+in.Batch, in.Items)})
	}
	return out
}
