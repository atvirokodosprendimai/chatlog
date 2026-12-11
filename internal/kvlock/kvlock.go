// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package kvlock names the lock keys of the kv (docs/kv-lock.md): a note lock/<prefix> holding "append" makes every key
// under <prefix> append-only. It is pure: the store reads the locks, the CLI writes them, the MCP server refuses a change
// to one; all three spell a lock key through this package, so they cannot drift apart.
package kvlock

import (
	"errors"
	"strings"
)

const (
	// Value is the one value that makes a lock key a lock; any other value locks nothing.
	Value = "append"
	// Root is the first segment of every lock key.
	Root = "lock"
	// global is the prefix a caller writes for the global notes (store.GlobalPrefix, kept here so the package stays pure).
	global = "global/"
)

// Key is the lock key, as a caller writes it to kv_write, that locks prefix: "global/lock/<p>" (a global note, which
// locks <p> in every project; <p> may itself start with global/ to lock the global notes) or, with project, "lock/<p>"
// (the project's own note, which locks <p> among that project's keys only). p is prefix without one trailing "/".
// Refused: an empty prefix, an empty segment, and a prefix under lock/, global/lock/ included (a lock key is never itself
// locked: such a lock would cover nothing).
func Key(prefix string, project bool) (string, error) {
	p := strings.TrimSuffix(prefix, "/")
	bare := strings.TrimPrefix(p, global)
	switch {
	case p == "":
		return "", errors.New("a lock names a prefix, e.g. island/ or global/")
	case strings.Contains("/"+p+"/", "//"):
		return "", errors.New("prefix " + prefix + ": an empty segment")
	case bare == Root || strings.HasPrefix(bare, Root+"/"):
		return "", errors.New("prefix " + prefix + ": the lock keys themselves are not locked; unlock is the way to remove one")
	}
	if project {
		return Root + "/" + p, nil
	}
	return global + Root + "/" + p, nil
}

// PrefixOf reads a key as a caller wrote it: when it is a lock key ("lock/<p>" or "global/lock/<p>") it returns the
// locked prefix p and whether the lock is a global note.
func PrefixOf(key string) (prefix string, isGlobal, ok bool) {
	k, isGlobal := strings.CutPrefix(key, global)
	p, ok := strings.CutPrefix(k, Root+"/")
	if !ok || p == "" {
		return "", false, false
	}
	return p, isGlobal, true
}

// Candidates are the prefixes whose lock would cover path, shortest first: "a/b/c" gives a, a/b, a/b/c. A lock on p
// covers the key p itself and every key under p/.
func Candidates(path string) []string {
	segs := strings.Split(path, "/")
	out := make([]string, len(segs))
	for i := range segs {
		out[i] = strings.Join(segs[:i+1], "/")
	}
	return out
}

// Unlock is the CLI command that removes the lock on prefix: the one way out a refusal names. project is "" for a
// global lock, else the project the lock note lives in, as people name it (an alias or [short key]).
func Unlock(prefix, project string) string {
	if project == "" {
		return "chatlog kv unlock " + prefix
	}
	return "chatlog kv unlock --project " + project + " " + prefix
}
