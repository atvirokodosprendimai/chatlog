// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func TestWakeFlags(t *testing.T) {
	kinds := []string{"compact", "clear", "start"}
	ok := WakeFlagsIn{Kind: "start", Kinds: kinds, MaxHops: 3}
	with := func(f func(*WakeFlagsIn)) WakeFlagsIn { in := ok; f(&in); return in }
	for _, c := range []struct {
		name string
		in   WakeFlagsIn
		want WakeFlagsOut
	}{
		{"plain", ok, WakeFlagsOut{}},
		{"unknown kind", with(func(in *WakeFlagsIn) { in.Kind = "x" }), WakeFlagsOut{Err: "--kind: one of compact, clear, start"}},
		{"dump with a directory", with(func(in *WakeFlagsIn) { in.DumpSet, in.Dump = true, "/d" }), WakeFlagsOut{}},
		{"dump with the digest flags", with(func(in *WakeFlagsIn) { in.DumpSet, in.Dump, in.DigestAsked = true, "/d", true }),
			WakeFlagsOut{Err: "--dump DIR writes the wake list into DIR; it cannot go with --digest, --kind or --bytes, and DIR is required"}},
		{"dump with no directory", with(func(in *WakeFlagsIn) { in.DumpSet = true }),
			WakeFlagsOut{Err: "--dump DIR writes the wake list into DIR; it cannot go with --digest, --kind or --bytes, and DIR is required"}},
		{"follow in range", with(func(in *WakeFlagsIn) { in.FollowSet, in.Follow = true, 3 }), WakeFlagsOut{}},
		{"follow zero turns them off", with(func(in *WakeFlagsIn) { in.FollowSet = true }), WakeFlagsOut{}},
		{"follow past the cap", with(func(in *WakeFlagsIn) { in.FollowSet, in.Follow = true, 4 }),
			WakeFlagsOut{Err: "--follow N walks the wake list's follow lines N hops (0..3, 0 turns them off), and only the list's: drop --digest, --kind and --bytes to see the list with it"}},
		{"follow negative", with(func(in *WakeFlagsIn) { in.FollowSet, in.Follow = true, -1 }),
			WakeFlagsOut{Err: "--follow N walks the wake list's follow lines N hops (0..3, 0 turns them off), and only the list's: drop --digest, --kind and --bytes to see the list with it"}},
		{"follow with the digest flags", with(func(in *WakeFlagsIn) { in.FollowSet, in.DigestAsked = true, true }),
			WakeFlagsOut{Err: "--follow N walks the wake list's follow lines N hops (0..3, 0 turns them off), and only the list's: drop --digest, --kind and --bytes to see the list with it"}},
		{"follow value without the flag is ignored", with(func(in *WakeFlagsIn) { in.Follow = 9 }), WakeFlagsOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := WakeFlags(c.in); got != c.want {
				t.Errorf("WakeFlags(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestAutolinkFlags(t *testing.T) {
	sim := AutolinkFlagsIn{Similar: true, MinLinks: 3, K: 5, MinScoreSet: true, MinScore: 0.5}
	with := func(base AutolinkFlagsIn, f func(*AutolinkFlagsIn)) AutolinkFlagsIn { f(&base); return base }
	for _, c := range []struct {
		name string
		in   AutolinkFlagsIn
		want string
	}{
		{"the plain run", AutolinkFlagsIn{}, ""},
		{"min-links without similar", AutolinkFlagsIn{MinLinksSet: true}, "--min-links goes with --similar"},
		{"k without similar", AutolinkFlagsIn{KSet: true}, "--k goes with --similar"},
		{"min-score without similar", AutolinkFlagsIn{MinScoreSet: true}, "--min-score goes with --similar"},
		{"clusters without similar", AutolinkFlagsIn{ClustersSet: true}, "--clusters goes with --similar"},
		{"two runs", AutolinkFlagsIn{Undo: true, Dangling: true}, "--similar, --undo, --dangling and --apply are four runs: one at a time"},
		{"all without dry", AutolinkFlagsIn{All: true}, "--all goes with --dry"},
		{"all with dry", AutolinkFlagsIn{All: true, Dry: true}, ""},
		{"undo-file with another run", AutolinkFlagsIn{UndoFileSet: true, UndoFile: "u", Undo: true, UndoName: "f"}, "--undo-file goes with the plain autolink run"},
		{"undo-file with dry", AutolinkFlagsIn{UndoFileSet: true, UndoFile: "u", Dry: true}, "--undo-file goes with a run that writes; --dry writes nothing"},
		{"apply with dry", AutolinkFlagsIn{Apply: true, ApplyName: "p", Dry: true}, "--apply writes; --dry writes nothing: print the plan with --dangling instead"},
		{"undo names no file", AutolinkFlagsIn{Undo: true}, "--undo and --apply name a file"},
		{"apply names no file", AutolinkFlagsIn{Apply: true}, "--undo and --apply name a file"},
		{"undo-file names no file", AutolinkFlagsIn{UndoFileSet: true}, "--undo-file names a file"},
		{"dangling with prefixes", AutolinkFlagsIn{Dangling: true, Args: []string{"a/"}}, "--undo, --dangling and --apply take no prefixes, got [a/]"},
		{"undo with prefixes", AutolinkFlagsIn{Undo: true, UndoName: "f", Args: []string{"a/", "b/"}}, "--undo, --dangling and --apply take no prefixes, got [a/ b/]"},
		{"similar run", sim, ""},
		{"similar min-links under 1", with(sim, func(in *AutolinkFlagsIn) { in.MinLinks = 0 }), "--min-links: 1 or more"},
		{"similar k under 1", with(sim, func(in *AutolinkFlagsIn) { in.K = 0 }), "--k: 1 or more"},
		{"clusters without dry", with(sim, func(in *AutolinkFlagsIn) { in.Clusters = true }), "--clusters goes with --dry: it prints, it writes nothing"},
		{"clusters with dry", with(sim, func(in *AutolinkFlagsIn) { in.Clusters, in.Dry = true, true }), ""},
		{"score above 1", with(sim, func(in *AutolinkFlagsIn) { in.MinScore = 1.5 }), "--min-score is a cosine, -1 to 1"},
		{"score below -1", with(sim, func(in *AutolinkFlagsIn) { in.MinScore = -1.5 }), "--min-score is a cosine, -1 to 1"},
		{"score at the edge", with(sim, func(in *AutolinkFlagsIn) { in.MinScore = -1 }), ""},
		{"write without a score", with(sim, func(in *AutolinkFlagsIn) { in.MinScoreSet, in.MinScore = false, 0 }),
			"--similar writes only with --min-score: run it with --dry first and pick the score from what it prints"},
		{"dry without a score", with(sim, func(in *AutolinkFlagsIn) { in.MinScoreSet, in.MinScore, in.Dry = false, 0, true }), ""},
		{"from with dry", AutolinkFlagsIn{From: "f", Dry: true}, ""},
		{"from with dangling", AutolinkFlagsIn{From: "f", Dangling: true}, ""},
		{"from writes", AutolinkFlagsIn{From: "f"}, "--from reads an export and writes nothing: with --dry or --dangling"},
		{"from with similar", with(sim, func(in *AutolinkFlagsIn) { in.From, in.Dry = "f", true }), "--from reads an export and writes nothing: with --dry or --dangling"},
		{"from with undo-file", AutolinkFlagsIn{From: "f", Dry: true, UndoFileSet: true, UndoFile: "u"}, "--undo-file goes with a run that writes; --dry writes nothing"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := AutolinkFlags(c.in); got.Err != c.want {
				t.Errorf("AutolinkFlags(%+v).Err = %q, want %q", c.in, got.Err, c.want)
			}
		})
	}
}

func TestSweepFlags(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SweepFlagsIn
		want SweepFlagsOut
	}{
		{"default", SweepFlagsIn{MinAge: 3}, SweepFlagsOut{}},
		{"zero days", SweepFlagsIn{}, SweepFlagsOut{}},
		{"the cap", SweepFlagsIn{MinAge: 36500}, SweepFlagsOut{}},
		{"arguments", SweepFlagsIn{Args: []string{"x"}, MinAge: 3}, SweepFlagsOut{Err: "sweep takes no arguments, got [x]"}},
		{"negative age", SweepFlagsIn{MinAge: -1}, SweepFlagsOut{Err: "--min-age: days, 0 or more", RangeErr: "--min-age is days, 0 to 36500"}},
		{"too many days is the later refusal", SweepFlagsIn{MinAge: 36501}, SweepFlagsOut{RangeErr: "--min-age is days, 0 to 36500"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SweepFlags(c.in); got != c.want {
				t.Errorf("SweepFlags(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestAutolinkHint(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AutolinkHintIn
		want HintOut
	}{
		{"prefixes given", AutolinkHintIn{Given: 1}, HintOut{}},
		{"the role holds some", AutolinkHintIn{Role: 2}, HintOut{}},
		{"none anywhere", AutolinkHintIn{}, HintOut{Line: "no autolink prefixes: set the role system/autolink (docs/system.md) or pass prefixes"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := AutolinkHint(c.in); got != c.want {
				t.Errorf("AutolinkHint(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestSweepHint(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SweepHintIn
		want HintOut
	}{
		{"swept some", SweepHintIn{N: 1}, HintOut{}},
		{"skipped some", SweepHintIn{Skipped: 1}, HintOut{}},
		{"the role holds a prefix", SweepHintIn{Stale: 1}, HintOut{}},
		{"nothing at all", SweepHintIn{}, HintOut{Line: "no stale prefixes and nothing past an expiry to sweep: set the role system/stale (docs/system.md) to sweep old notes"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SweepHint(c.in); got != c.want {
				t.Errorf("SweepHint(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestChannelHint(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ChannelHintIn
		want HintOut
	}{
		{"channel off", ChannelHintIn{}, HintOut{}},
		{"prefixes given", ChannelHintIn{On: true, Given: 1}, HintOut{}},
		{"the role holds some", ChannelHintIn{On: true, Role: 1}, HintOut{}},
		{"on and none", ChannelHintIn{On: true}, HintOut{Line: "channel on, no prefixes: no queue push is sent; set system/channel or --channel-prefixes"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ChannelHint(c.in); got != c.want {
				t.Errorf("ChannelHint(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}
