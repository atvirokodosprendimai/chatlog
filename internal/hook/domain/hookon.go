// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
	"time"
)

// OwedMark begins each owed text, then its time (RFC 3339, UTC, with the date: a session may resume days later) and ": ".
const OwedMark = "denied at "

// OwedTTL is the age past which an owed text is dropped when taken: a resumed session hears no stale denial as now.
const OwedTTL = 12 * time.Hour

// OwedTextIn is a denied call's text and when it was denied.
type OwedTextIn struct {
	At   time.Time
	Text string
}

// OwedTextOut is the text as it is kept, marked with its time.
type OwedTextOut struct{ Text string }

// OwedText marks a text with the time it was denied (UTC, RFC 3339).
func OwedText(in OwedTextIn) OwedTextOut {
	return OwedTextOut{Text: OwedMark + in.At.UTC().Format(time.RFC3339) + ": " + in.Text}
}

// OwedJoinIn is the owed text kept so far, the newest text, and the most bytes the owed text may hold.
type OwedJoinIn struct {
	Prev, Text string
	Max        int
}

// OwedJoinOut is the owed text with the newest under it.
type OwedJoinOut struct{ Text string }

// OwedJoin puts text under the owed text prev; past Max the oldest lines go first, never the newest text's own (it is
// cut alone already), so the newest denial's text is the one kept.
func OwedJoin(in OwedJoinIn) OwedJoinOut {
	s := in.Text
	if in.Prev != "" {
		s = in.Prev + "\n" + in.Text
	}
	for len(s) > in.Max && len(s) > len(in.Text) {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			break
		}
		s = s[i+1:]
	}
	return OwedJoinOut{Text: s}
}

// OwedFreshIn is the owed text taken and the hook's time.
type OwedFreshIn struct {
	Text string
	Now  time.Time
}

// OwedFreshOut is the owed text still fresh and how many texts were dropped.
type OwedFreshOut struct {
	Text    string
	Dropped int
}

// OwedFresh drops the owed texts older than OwedTTL at Now: a text is its marked line and the lines under it up to the
// next mark. Lines above the first mark (the cap cut their mark away) have no time and are kept.
func OwedFresh(in OwedFreshIn) OwedFreshOut {
	if in.Text == "" {
		return OwedFreshOut{}
	}
	var kept []string
	keep, dropped := true, 0
	for _, line := range strings.Split(in.Text, "\n") {
		if rest, ok := strings.CutPrefix(line, OwedMark); ok {
			stamp, _, _ := strings.Cut(rest, ": ")
			at, err := time.Parse(time.RFC3339, stamp)
			if keep = err != nil || in.Now.Sub(at) <= OwedTTL; !keep {
				dropped++
			}
		}
		if keep {
			kept = append(kept, line)
		}
	}
	return OwedFreshOut{Text: strings.Join(kept, "\n"), Dropped: dropped}
}

// FiredIn is one note that acted: its action, the hash of its word, its count, and the keys a rag said (HasFound).
type FiredIn struct {
	Action, Hash string
	Count        int64
	Found        int
	HasFound     bool
}

// FiredOut is the input of the HookOn row.
type FiredOut struct{ Input string }

// Fired is the input a HookOn row stores: "<action> key=<hash> count=<n>", and for a rag " found=<keys said>".
func Fired(in FiredIn) FiredOut {
	s := fmt.Sprintf("%s key=%s count=%d", in.Action, in.Hash, in.Count)
	if in.HasFound {
		s += fmt.Sprintf(" found=%d", in.Found)
	}
	return FiredOut{Input: s}
}
