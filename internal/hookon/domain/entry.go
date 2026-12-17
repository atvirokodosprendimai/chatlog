// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "strings"

// ParseEntryIn is the word of a note's entry parameter.
type ParseEntryIn struct{ Word string }

// ParseEntryOut is the entry the word names; OK is false for any other word.
type ParseEntryOut struct {
	Entry string
	OK    bool
}

// ParseEntry reads the entry parameter: any, cli or sdk, exactly; no other word, not even another case.
func ParseEntry(in ParseEntryIn) ParseEntryOut {
	switch in.Word {
	case "any", "cli", "sdk":
		return ParseEntryOut{Entry: in.Word, OK: true}
	}
	return ParseEntryOut{}
}

// EntryActsIn is a note's entry and the session's entrypoint (CLAUDE_CODE_ENTRYPOINT as the hook read it, "" unknown).
type EntryActsIn struct{ Entry, Entrypoint string }

// EntryActsOut says whether the note acts in the session.
type EntryActsOut struct{ Acts bool }

// EntryActs decides whether a note acts in the caller's session: "" and any: always; cli: only when the entrypoint
// starts with cli; sdk: only when it starts with sdk. Any other word (Parse never lets one through) does not act.
//
// PROMISE: an empty or other entrypoint (an older client, a test) is unknown, and cli and sdk notes never act on it: a
// gate never fires on what it cannot name.
func EntryActs(in EntryActsIn) EntryActsOut {
	switch in.Entry {
	case "", "any":
		return EntryActsOut{Acts: true}
	case "cli":
		return EntryActsOut{Acts: strings.HasPrefix(in.Entrypoint, "cli")}
	case "sdk":
		return EntryActsOut{Acts: strings.HasPrefix(in.Entrypoint, "sdk")}
	}
	return EntryActsOut{}
}
