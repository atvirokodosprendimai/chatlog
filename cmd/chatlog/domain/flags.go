// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"slices"
	"strings"
)

// WakeFlagsIn is the flags of `chatlog wake` that decide whether a run is refused. DigestAsked is --digest, or --kind
// or --bytes given.
type WakeFlagsIn struct {
	Kind        string
	Kinds       []string
	DigestAsked bool
	DumpSet     bool
	Dump        string
	FollowSet   bool
	Follow      int64
	MaxHops     int
}

// WakeFlagsOut is why the flag mix is refused ("" when it is not).
type WakeFlagsOut struct{ Err string }

// WakeFlags refuses an unknown --kind, a --dump that goes with the digest flags or names no directory, and a --follow
// outside 0..MaxHops or beside the digest flags.
func WakeFlags(in WakeFlagsIn) WakeFlagsOut {
	if !slices.Contains(in.Kinds, in.Kind) {
		return WakeFlagsOut{Err: fmt.Sprintf("--kind: one of %s", strings.Join(in.Kinds, ", "))}
	}
	if in.DumpSet && (in.DigestAsked || in.Dump == "") {
		return WakeFlagsOut{Err: "--dump DIR writes the wake list into DIR; it cannot go with --digest, --kind or --bytes, and DIR is required"}
	}
	if in.FollowSet && (in.DigestAsked || in.Follow < 0 || in.Follow > int64(in.MaxHops)) {
		return WakeFlagsOut{Err: fmt.Sprintf("--follow N walks the wake list's follow lines N hops (0..%d, 0 turns them off), and only the list's: drop --digest, --kind and --bytes to see the list with it", in.MaxHops)}
	}
	return WakeFlagsOut{}
}

// AutolinkFlagsIn is the flags and arguments of `chatlog kv autolink`. A name ending Set says the flag was given.
type AutolinkFlagsIn struct {
	Similar, Dangling, Dry, All, Clusters bool
	Undo, Apply                           bool // --undo / --apply given
	UndoFileSet                           bool
	UndoFile, UndoName, ApplyName, From   string
	Args                                  []string
	MinLinksSet, KSet, MinScoreSet        bool
	ClustersSet                           bool
	MinLinks, K                           int64
	MinScore                              float64
}

// AutolinkFlagsOut is why the flag mix is refused ("" when it is not).
type AutolinkFlagsOut struct{ Err string }

// AutolinkFlags refuses a flag mix that names no single run, a flag that goes with another one that is missing, an
// empty file name, a count under 1, a score outside -1..1, and an --from that is not a read-only run.
func AutolinkFlags(in AutolinkFlagsIn) AutolinkFlagsOut {
	for _, f := range []struct {
		name string
		set  bool
	}{{"min-links", in.MinLinksSet}, {"k", in.KSet}, {"min-score", in.MinScoreSet}, {"clusters", in.ClustersSet}} {
		if f.set && !in.Similar {
			return AutolinkFlagsOut{Err: fmt.Sprintf("--%s goes with --similar", f.name)}
		}
	}
	modes := 0
	for _, on := range []bool{in.Similar, in.Undo, in.Dangling, in.Apply} {
		if on {
			modes++
		}
	}
	switch {
	case modes > 1:
		return AutolinkFlagsOut{Err: "--similar, --undo, --dangling and --apply are four runs: one at a time"}
	case in.All && !in.Dry:
		return AutolinkFlagsOut{Err: "--all goes with --dry"}
	case in.UndoFileSet && modes > 0:
		return AutolinkFlagsOut{Err: "--undo-file goes with the plain autolink run"}
	case in.UndoFileSet && in.Dry:
		return AutolinkFlagsOut{Err: "--undo-file goes with a run that writes; --dry writes nothing"}
	case in.Apply && in.Dry:
		return AutolinkFlagsOut{Err: "--apply writes; --dry writes nothing: print the plan with --dangling instead"}
	case (in.Undo || in.Apply) && in.UndoName+in.ApplyName == "":
		return AutolinkFlagsOut{Err: "--undo and --apply name a file"}
	case in.UndoFileSet && in.UndoFile == "":
		return AutolinkFlagsOut{Err: "--undo-file names a file"}
	case (in.Undo || in.Dangling || in.Apply) && len(in.Args) > 0:
		return AutolinkFlagsOut{Err: fmt.Sprintf("--undo, --dangling and --apply take no prefixes, got %v", in.Args)}
	}
	if in.Similar {
		switch {
		case in.MinLinks < 1:
			return AutolinkFlagsOut{Err: "--min-links: 1 or more"}
		case in.K < 1:
			return AutolinkFlagsOut{Err: "--k: 1 or more"}
		case in.Clusters && !in.Dry:
			return AutolinkFlagsOut{Err: "--clusters goes with --dry: it prints, it writes nothing"}
		case !(in.MinScore >= -1 && in.MinScore <= 1): // NaN too
			return AutolinkFlagsOut{Err: "--min-score is a cosine, -1 to 1"}
		case !in.MinScoreSet && !in.Dry:
			return AutolinkFlagsOut{Err: "--similar writes only with --min-score: run it with --dry first and pick the score from what it prints"}
		}
	}
	if in.From != "" && (in.Similar || in.Undo || in.Apply || in.UndoFileSet || !(in.Dry || in.Dangling)) {
		return AutolinkFlagsOut{Err: "--from reads an export and writes nothing: with --dry or --dangling"}
	}
	return AutolinkFlagsOut{}
}

// SweepFlagsIn is the arguments and --min-age of `chatlog kv sweep`.
type SweepFlagsIn struct {
	Args   []string
	MinAge int64
}

// SweepFlagsOut is why the line is refused ("" when it is not). RangeErr is the refusal of a --min-age past 36500
// days, which the command makes after it has opened the store.
type SweepFlagsOut struct{ Err, RangeErr string }

// SweepFlags refuses arguments and a negative --min-age; RangeErr names a --min-age that is too many days.
func SweepFlags(in SweepFlagsIn) SweepFlagsOut {
	var out SweepFlagsOut
	switch {
	case len(in.Args) > 0:
		out.Err = fmt.Sprintf("sweep takes no arguments, got %v", in.Args)
	case in.MinAge < 0:
		out.Err = "--min-age: days, 0 or more"
	}
	if in.MinAge < 0 || in.MinAge > 36500 {
		out.RangeErr = "--min-age is days, 0 to 36500"
	}
	return out
}

// AutolinkHintIn counts the prefixes given and the ones the autolink role holds.
type AutolinkHintIn struct{ Given, Role int }

// HintOut is a stderr line ("" says nothing).
type HintOut struct{ Line string }

// AutolinkHint is the line of an autolink run that reads no note because no prefix was given and the role holds none.
func AutolinkHint(in AutolinkHintIn) HintOut {
	if in.Given > 0 || in.Role > 0 {
		return HintOut{}
	}
	return HintOut{Line: "no autolink prefixes: set the role system/autolink (docs/system.md) or pass prefixes"}
}

// SweepHintIn is what a sweep found (N swept, Skipped) and how many prefixes the stale role holds.
type SweepHintIn struct{ N, Skipped, Stale int }

// SweepHint is the line of a sweep that found nothing while the stale role holds no prefix.
func SweepHint(in SweepHintIn) HintOut {
	if in.N > 0 || in.Skipped > 0 || in.Stale > 0 {
		return HintOut{}
	}
	return HintOut{Line: "no stale prefixes and nothing past an expiry to sweep: set the role system/stale (docs/system.md) to sweep old notes"}
}

// ChannelHintIn says whether the channel is on, how many prefixes were given and how many the channel role holds.
type ChannelHintIn struct {
	On          bool
	Given, Role int
}

// ChannelHint is the line of an mcp server whose channel is on with no queue prefix from the flag, the env or the role.
func ChannelHint(in ChannelHintIn) HintOut {
	if !in.On || in.Given > 0 || in.Role > 0 {
		return HintOut{}
	}
	return HintOut{Line: "channel on, no prefixes: no queue push is sent; set system/channel or --channel-prefixes"}
}
