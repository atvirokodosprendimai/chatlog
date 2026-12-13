// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// LinkedBodyMax is the most bytes of one note's body a matched situation prints; the rest is named with the call that
// reads it whole.
const LinkedBodyMax = 2000

// ValueKey says whether a key linked to a situation is printed whole when the situation matches: a key under a
// knowledge shelf or the tools shelf (roles knowledge and tools), or its global/ form. Any other key stays a name in
// the rules: list.
func (s Shelves) ValueKey(key string) bool {
	k := strings.TrimPrefix(key, "global/")
	if tools := s.Roles.Prefix("tools"); tools != "" && strings.HasPrefix(k, tools) {
		return true
	}
	return s.Roles.HasPrefix("knowledge", k)
}

// KeyMark is what a printed note is remembered by in a session: its key and a short hash of its value and body, so a
// changed value is printed again.
func KeyMark(e store.KV) string {
	h := sha256.Sum256([]byte(e.Value + "\x00" + e.Body))
	return e.Key + "@" + hex.EncodeToString(h[:6])
}

// LinkedIn is what LinkedValues is given: the linked notes read with their bodies, which of them this session already
// printed, and the byte cap of the block.
type LinkedIn struct {
	Rows []store.KV      // the notes linked to the matched situations, values and bodies
	Seen map[string]bool // KeyMark of each note already printed this session
	Cap  int             // bytes the printed notes may take, all together
}

// LinkedOut is the block a matched situation adds and what it printed.
type LinkedOut struct {
	Text    string   // "" when nothing is printed and nothing left out
	Printed []string // KeyMark of each note printed, to be recorded
	Left    []string // the keys the cap left out: not recorded, so printed at the next match
}

// LinkedValues is the notes linked to a matched situation printed whole, each once a session while its value stands:
// a name is not the lesson. A note already printed is left to the rules: list; one past the cap is named with the call
// that reads it, never cut silently.
func (s Shelves) LinkedValues(in LinkedIn) LinkedOut {
	var out LinkedOut
	var items []string
	used := 0
	for _, e := range in.Rows {
		if !s.ValueKey(e.Key) || in.Seen[KeyMark(e)] {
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
		out.Printed = append(out.Printed, KeyMark(e))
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
