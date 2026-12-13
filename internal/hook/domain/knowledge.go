// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The words CHATLOG_KNOW_HOOK takes; empty is KnowAuto.
const (
	KnowAuto = "auto" // on only in a session the SDK started (claude -p): an interactive one hears each line through its channel
	KnowOn   = "on"
	KnowOff  = "off"
)

// KnowMax is the most knowledge lines one prompt prints; the rest are counted, with the read that lists them.
const KnowMax = 10

// KnowHeader opens the knowledge part of a prompt.
const KnowHeader = "new global knowledge since your start:"

// KnowModeIn is the switch as the caller read it from the environment: CHATLOG_KNOW_HOOK and CLAUDE_CODE_ENTRYPOINT.
type KnowModeIn struct{ Word, Entrypoint string }

// KnowModeOut is whether the knowledge lines are printed; Unknown holds a word that is none of the switch's (On is false).
type KnowModeOut struct {
	On      bool
	Unknown string
}

// KnowMode reads the switch. auto (or nothing) is on only when the entrypoint starts with "sdk": claude -p says sdk-cli,
// an interactive session says cli. An unknown word turns the lines off; it is said in the log, it never stops the hook.
func KnowMode(in KnowModeIn) KnowModeOut {
	switch strings.ToLower(strings.TrimSpace(in.Word)) {
	case "", KnowAuto:
		return KnowModeOut{On: strings.HasPrefix(in.Entrypoint, "sdk")}
	case KnowOn, "1", "true", "yes":
		return KnowModeOut{On: true}
	case KnowOff, "0", "false", "no":
		return KnowModeOut{}
	}
	return KnowModeOut{Unknown: in.Word}
}

// KnowTextIn is the knowledge lines to print, each key once, in order, and when the first of them was written.
type KnowTextIn struct {
	Items []string
	First time.Time
}

// KnowTextOut is the knowledge part of a prompt; "" for none.
type KnowTextOut struct{ Text string }

// KnowText is the knowledge part of a prompt: at most KnowMax of the items, then how many more and since when.
func KnowText(in KnowTextIn) KnowTextOut {
	if len(in.Items) == 0 {
		return KnowTextOut{}
	}
	shown := in.Items[:min(len(in.Items), KnowMax)]
	s := KnowHeader + "\n" + strings.Join(shown, "\n")
	if n := len(in.Items) - len(shown); n > 0 {
		s += fmt.Sprintf("\nand %d more: kv_read changed_since %s", n, in.First.UTC().Format(time.RFC3339))
	}
	return KnowTextOut{Text: s}
}

// ValidSessionIn is a session id.
type ValidSessionIn struct{ ID string }

// ValidSessionOut says the id may name a file.
type ValidSessionOut struct{ OK bool }

// ValidSession says a session id may name a file: letters, digits and '-', as Claude Code's UUIDs are.
func ValidSession(in ValidSessionIn) ValidSessionOut {
	if in.ID == "" || len(in.ID) > 128 {
		return ValidSessionOut{}
	}
	for _, c := range in.ID {
		if !(c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return ValidSessionOut{}
		}
	}
	return ValidSessionOut{OK: true}
}

// CursorIn is the text of a cursor file.
type CursorIn struct{ Text string }

// CursorOut is the offset the file holds; OK is false when it holds none.
type CursorOut struct {
	Off int64
	OK  bool
}

// ParseCursor reads a cursor file's text: a non-negative decimal offset, spaces around it ignored.
func ParseCursor(in CursorIn) CursorOut {
	n, err := strconv.ParseInt(strings.TrimSpace(in.Text), 10, 64)
	if err != nil || n < 0 {
		return CursorOut{}
	}
	return CursorOut{Off: n, OK: true}
}

// CursorText is what a cursor file holds for an offset.
func CursorText(off int64) string { return strconv.FormatInt(off, 10) + "\n" }

// NextIn is one read of the events file from Off: the file's size then, where the read began (From, when Read), how
// many bytes it returned (N), the length of each finished line in it, and the most one read returns (ReadMax).
type NextIn struct {
	Off, Size, From int64
	N               int
	Read            bool
	LineLens        []int
	ReadMax         int
}

// NextOut is the cursor after the read.
type NextOut struct{ Next int64 }

// Next is the cursor after one read from Off: past the last finished line. With nothing read, the file was as long as
// Off, or shorter (replaced, 0 now). A full read with no finished line in it is skipped whole: no push writes such a
// line, and the rest of it reads as a line that is not an event.
func Next(in NextIn) NextOut {
	if !in.Read {
		return NextOut{Next: min(in.Off, in.Size)}
	}
	if len(in.LineLens) == 0 && in.N >= in.ReadMax {
		return NextOut{Next: in.From + int64(in.N)}
	}
	n := in.From
	for _, l := range in.LineLens {
		n += int64(l) + 1
	}
	return NextOut{Next: n}
}
