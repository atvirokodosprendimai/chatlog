// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/kvtool: over plain values (notes, edges, heads, keys, prefixes and patterns
// already read) it finds the edges a value names, judges which edges dangle and how to fix them, selects the stale
// notes of a sweep, ranks and clusters the pairs --similar finds, and shapes every report and file line the tool
// writes. It reads no store, vector index, clock or file and writes nothing: a reader or a writer handed in is all it
// touches. The store, the roles and the vector index reach it through internal/kvtool/translate.go.
//
// Intent: the decisions of autolink, --similar, dangling, undo and sweep are testable offline, In -> T -> Out.
// Invariants: every exported func takes one In by value and returns one Out (and an error when it can fail); the
// same In gives the same Out; nothing here reads the time, only a Now handed in.
package domain

import "time"

// Link is one edge: s is a key, o a key or a pointer. By says who stated it, OProject the project the object lives in.
// Its fields and tags are those of store.Link, so the shell converts one into the other.
type Link struct {
	S        string `json:"s"`
	P        string `json:"p"`
	O        string `json:"o"`
	By       string `json:"by,omitempty"`
	OProject string `json:"o_project,omitempty"`
}

// Note is one key's last value and the time of its last write.
type Note struct {
	Key, Value string
	Time       time.Time
}

// Edge is a link seen from one of its ends: out of a key it is {p, o}, into a key {s, p}; OProject, on an out-edge,
// names the project its object lives in ("" when it is in the reader's own scope).
type Edge struct {
	S, P, O, OProject string
}

// EdgesIn is the keys one chunk read edges for and the out and in edges the read gave, by key.
type EdgesIn struct {
	Keys    []string
	Out, In map[string][]Edge
}
