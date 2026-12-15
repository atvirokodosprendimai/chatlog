// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// LinkedBodyMax is the most bytes of one note's body a matched situation prints; the rest is named with the call that
// reads it whole.
const LinkedBodyMax = 2000

// ValueKeyIn is a key linked to a situation, the tools prefix ("" holds none) and the knowledge shelves.
type ValueKeyIn struct {
	Key, Tools string
	Knowledge  []string
}

// ValueKeyOut says whether the key is printed whole when its situation matches.
type ValueKeyOut struct{ Value bool }

// ValueKey says whether a key linked to a situation is printed whole: a key under a knowledge shelf or the tools
// shelf, or its global/ form. Any other key stays a name in the rules: list.
func ValueKey(in ValueKeyIn) ValueKeyOut {
	k := strings.TrimPrefix(in.Key, "global/")
	if in.Tools != "" && strings.HasPrefix(k, in.Tools) {
		return ValueKeyOut{Value: true}
	}
	return ValueKeyOut{Value: slices.ContainsFunc(in.Knowledge, func(p string) bool { return strings.HasPrefix(k, p) })}
}

// KeyMarkIn is a note's key, value and body.
type KeyMarkIn struct{ Key, Value, Body string }

// KeyMarkOut is what a printed note is remembered by in a session.
type KeyMarkOut struct{ Mark string }

// KeyMark is its key and a short hash of its value and body, so a changed value is printed again.
func KeyMark(in KeyMarkIn) KeyMarkOut {
	h := sha256.Sum256([]byte(in.Value + "\x00" + in.Body))
	return KeyMarkOut{Mark: in.Key + "@" + hex.EncodeToString(h[:6])}
}

// LinkedValuesIn is the linked notes read with their bodies, which of them this session already printed (by KeyMark),
// the byte cap of the block, and the shelves that decide which are printed whole.
type LinkedValuesIn struct {
	Rows      []Note
	Seen      map[string]bool
	Cap       int
	Tools     string
	Knowledge []string
}

// LinkedValuesOut is the block a matched situation adds and what it printed.
type LinkedValuesOut struct {
	Text    string   // "" when nothing is printed and nothing left out
	Printed []string // KeyMark of each note printed, to be recorded
	Left    []string // the keys the cap left out: not recorded, so printed at the next match
}

// LinkedValues is the notes linked to a matched situation printed whole, each once a session while its value stands:
// a name is not the lesson. A note already printed is left to the rules: list; one past the cap is named with the call
// that reads it, never cut silently.
func LinkedValues(in LinkedValuesIn) LinkedValuesOut {
	var out LinkedValuesOut
	var items []string
	used := 0
	for _, e := range in.Rows {
		mark := KeyMark(KeyMarkIn{Key: e.Key, Value: e.Value, Body: e.Body}).Mark
		if !ValueKey(ValueKeyIn{Key: e.Key, Tools: in.Tools, Knowledge: in.Knowledge}).Value || in.Seen[mark] {
			continue
		}
		item := e.Key + ": " + e.Value
		if e.Body != "" {
			item += "\n" + cutBody(e.Key, e.Body)
		}
		if used+len(item) > in.Cap {
			out.Left = append(out.Left, e.Key)
			continue
		}
		used += len(item)
		items = append(items, item)
		out.Printed = append(out.Printed, mark)
	}
	if len(items)+len(out.Left) == 0 {
		return out
	}
	out.Text = "linked notes, whole (each once a session while its value stands):"
	if len(items) > 0 {
		out.Text += "\n" + strings.Join(items, "\n")
	}
	if len(out.Left) > 0 {
		keys, _ := json.Marshal(out.Left) // a []string always marshals
		out.Text += fmt.Sprintf("\nleft out by hooks.karma_bytes (%d bytes; printed at the next match): kv_read keys %s full 1", in.Cap, keys)
	}
	return out
}

// cutBody keeps at most LinkedBodyMax bytes of a body, on a rune boundary, and says how to read the rest.
func cutBody(key, body string) string {
	if len(body) <= LinkedBodyMax {
		return body
	}
	n := LinkedBodyMax
	for n > 0 && !utf8.RuneStart(body[n]) {
		n--
	}
	return body[:n] + "[body cut: kv_read " + key + " full 1]"
}
