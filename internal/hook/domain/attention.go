// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "strings"

// NoteKeyIn is a note's key as stored, the global prefix and the attention prefix.
type NoteKeyIn struct{ Key, GlobalPrefix, Prefix string }

// NoteKeyOut is the key under the attention prefix.
type NoteKeyOut struct{ Key string }

// NoteKey is a note's key with the global prefix and the attention prefix cut off.
func NoteKey(in NoteKeyIn) NoteKeyOut {
	return NoteKeyOut{Key: strings.TrimPrefix(strings.TrimPrefix(in.Key, in.GlobalPrefix), in.Prefix)}
}

// BadKeysIn is the attention prefix and the keys (under it) of the notes that did not read.
type BadKeysIn struct {
	Prefix string
	Keys   []string
}

// BadKeysOut is those notes' keys as stored.
type BadKeysOut struct{ Keys []string }

// BadKeys names the notes that did not read by their keys as stored.
func BadKeys(in BadKeysIn) BadKeysOut {
	var out []string
	for _, k := range in.Keys {
		out = append(out, in.Prefix+k)
	}
	return BadKeysOut{Keys: out}
}

// RowInputIn is the event that runs now, the prompt it carries and the answer it ends.
type RowInputIn struct{ Event, Prompt, Answer string }

// RowInputOut is the input of the row the event adds to the session's rows; Has is false when it adds none.
type RowInputOut struct {
	Input string
	Has   bool
}

// RowInput is the event that runs now as a row: a prompt's text, a stop's answer; its own row is written after the
// notes act, so the notes must see it added.
func RowInput(in RowInputIn) RowInputOut {
	switch in.Event {
	case "UserPromptSubmit":
		return RowInputOut{Input: in.Prompt, Has: true}
	case "Stop":
		return RowInputOut{Input: in.Answer, Has: true}
	}
	return RowInputOut{}
}
