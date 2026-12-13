// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestRolesSaid(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RolesSaidIn
		want RolesSaidOut
	}{
		{"read well", RolesSaidIn{}, RolesSaidOut{}},
		{"warnings are joined", RolesSaidIn{Warnings: []string{"a", "b"}}, RolesSaidOut{Said: "chatlog: warning: a; b"}},
		{"a failed read gives the defaults", RolesSaidIn{Failed: "no db"}, RolesSaidOut{Defaults: true, Said: "chatlog: the system/ notes were not read (no db): every role and text reads its default"}},
		{"a failure outranks warnings", RolesSaidIn{Failed: "x", Warnings: []string{"w"}}, RolesSaidOut{Defaults: true, Said: "chatlog: the system/ notes were not read (x): every role and text reads its default"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RolesSaid(c.in); got != c.want {
				t.Errorf("RolesSaid(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestLockStep(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LockStepIn
		want LockStepOut
	}{
		{"the read failed", LockStepIn{ReadFailed: true, Vals: []string{"append"}, Value: "append"}, LockStepOut{Step: LockFailRead}},
		{"the note vanished", LockStepIn{Value: "append"}, LockStepOut{Step: LockRetry}},
		{"already the lock", LockStepIn{Vals: []string{"append"}, Value: "append"}, LockStepOut{Step: LockAlready}},
		{"several, all the lock", LockStepIn{Vals: []string{"append", "append"}, Value: "append"}, LockStepOut{Step: LockAlready}},
		{"several, one other", LockStepIn{Vals: []string{"append", "x"}, Value: "append"}, LockStepOut{Step: LockKeepErr}},
		{"one other value", LockStepIn{Vals: []string{"x"}, Value: "append"}, LockStepOut{Step: LockReplace}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LockStep(c.in); got != c.want {
				t.Errorf("LockStep(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestLockText(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LockTextIn
		want LockTextOut
	}{
		{"locked", LockTextIn{Kind: "locked", P: "a", Key: "global/lock/a", Value: "append"}, LockTextOut{Text: "locked a: global/lock/a = append"}},
		{"already", LockTextIn{Kind: "already", P: "a", Key: "global/lock/a"}, LockTextOut{Text: "a is already locked (global/lock/a)"}},
		{"unlocked", LockTextIn{Kind: "unlocked", P: "a", Key: "global/lock/a"}, LockTextOut{Text: "unlocked a (global/lock/a deleted; its history stays)"}},
		{"not locked", LockTextIn{Kind: "not-locked", P: "a", Key: "global/lock/a", Value: "append"}, LockTextOut{Text: "a is not locked: no global/lock/a = append"}},
		{"unknown kind", LockTextIn{Kind: "x"}, LockTextOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LockText(c.in); got != c.want {
				t.Errorf("LockText(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestDescribeProject(t *testing.T) {
	for _, c := range []struct {
		name string
		in   DescribeProjectIn
		want DescribeProjectOut
	}{
		{"root commit", DescribeProjectIn{IDKey: "abc", IDRoot: "/r", Key: "abcdef", Short: "abc"},
			DescribeProjectOut{Text: "abc (key abcdef, found by the repository's root commit, from /r)"}},
		{"with aliases", DescribeProjectIn{IDKey: "abc", IDRoot: "/r", Key: "abcdef", Short: "abc", Names: []string{"one", "two"}},
			DescribeProjectOut{Text: "abc one two (key abcdef, found by the repository's root commit, from /r)"}},
		{"from the environment", DescribeProjectIn{IDKey: "abc", IDRoot: "/r", IDEnv: true, Key: "abcdef", Short: "abc"},
			DescribeProjectOut{Text: "abc (key abcdef, found by CHATLOG_PROJECT)"}},
		{"a path", DescribeProjectIn{IDKey: "path:/x", IDRoot: "/x", Key: "path:/x", Short: "path:/x"},
			DescribeProjectOut{Text: "path:/x (key path:/x, found by the path: no repository with a commit at /x)"}},
		{"unknown", DescribeProjectIn{IDKey: "unknown", Key: "unknown", Short: "unknown"},
			DescribeProjectOut{Text: "unknown (key unknown, found by no directory known)"}},
		{"the environment outranks a path", DescribeProjectIn{IDKey: "path:/x", IDRoot: "/x", IDEnv: true, Key: "k", Short: "k"},
			DescribeProjectOut{Text: "k (key k, found by CHATLOG_PROJECT)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DescribeProject(c.in); got != c.want {
				t.Errorf("DescribeProject(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestDoctorLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   DoctorLineIn
		want DoctorLineOut
	}{
		{"ok", DoctorLineIn{Name: "database", Detail: "fine"}, DoctorLineOut{Line: "ok    database: fine\n"}},
		{"a failure", DoctorLineIn{Name: "config", HasErr: true, Err: "bad"}, DoctorLineOut{Line: "FAIL  config: bad\n", Failed: true}},
		{"a warning counts", DoctorLineIn{Name: "config", HasErr: true, Err: "bad", Warn: true}, DoctorLineOut{Line: "WARN  config: bad\n", Warned: true}},
		{"an informative failure is a note", DoctorLineIn{Name: "server", HasErr: true, Err: "off", Info: true}, DoctorLineOut{Line: "note  server: off\n"}},
		{"a warning outranks info", DoctorLineIn{Name: "x", HasErr: true, Err: "e", Warn: true, Info: true}, DoctorLineOut{Line: "WARN  x: e\n", Warned: true}},
		{"no error: the flags are ignored", DoctorLineIn{Name: "x", Detail: "d", Warn: true, Info: true}, DoctorLineOut{Line: "ok    x: d\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DoctorLine(c.in); got != c.want {
				t.Errorf("DoctorLine(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestDoctorSummary(t *testing.T) {
	for _, c := range []struct {
		name string
		in   DoctorSummaryIn
		want DoctorSummaryOut
	}{
		{"all passed", DoctorSummaryIn{}, DoctorSummaryOut{}},
		{"failures", DoctorSummaryIn{Failed: 2}, DoctorSummaryOut{Err: "2 check(s) failed, 0 warned"}},
		{"warnings", DoctorSummaryIn{Warned: 1}, DoctorSummaryOut{Err: "0 check(s) failed, 1 warned"}},
		{"both", DoctorSummaryIn{Failed: 1, Warned: 3}, DoctorSummaryOut{Err: "1 check(s) failed, 3 warned"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DoctorSummary(c.in); got != c.want {
				t.Errorf("DoctorSummary(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestCellarBin(t *testing.T) {
	cellar := "/opt/homebrew/Cellar/chatlog/1.0/bin/chatlog"
	for _, c := range []struct {
		name string
		in   CellarBinIn
		want CellarBinOut
	}{
		{"none", CellarBinIn{}, CellarBinOut{}},
		{"a stable path", CellarBinIn{Bins: []string{"/usr/local/bin/chatlog"}}, CellarBinOut{}},
		{"the first inside a Cellar", CellarBinIn{Bins: []string{"/usr/local/bin/chatlog", cellar, "/Cellar/x"}},
			CellarBinOut{Bin: cellar, Err: "the settings run " + cellar + ", inside a versioned Homebrew dir that the next upgrade deletes: run chatlog install --bin $(brew --prefix)/bin/chatlog"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CellarBin(c.in); got != c.want {
				t.Errorf("CellarBin(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestBacklog(t *testing.T) {
	for _, c := range []struct {
		name string
		in   BacklogIn
		want BacklogOut
	}{
		{"all read", BacklogIn{Files: 3}, BacklogOut{Detail: "all 3 transcripts read"}},
		{"none at all", BacklogIn{}, BacklogOut{Detail: "all 0 transcripts read"}},
		{"behind", BacklogIn{Files: 5, Behind: 2, Bytes: 3 << 20}, BacklogOut{Err: "2 of 5 transcripts not fully read (3 MB): run chatlog ingest --all, or let the server catch up"}},
		{"behind by under a megabyte", BacklogIn{Files: 1, Behind: 1, Bytes: 1000}, BacklogOut{Err: "1 of 1 transcripts not fully read (0 MB): run chatlog ingest --all, or let the server catch up"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Backlog(c.in); got != c.want {
				t.Errorf("Backlog(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestFixLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FixLineIn
		want FixLineOut
	}{
		{"a copied kind", FixLineIn{Kind: "exchange", Chromem: 5, Chunks: 5, Copied: 5}, FixLineOut{Line: "exchange: chromem 5, chunks 5, copied 5, missing 0\n"}},
		{"a kind with missing ids", FixLineIn{Kind: "kv", Chromem: 4, Chunks: 3, Copied: 3, Missing: 1}, FixLineOut{Line: "kv: chromem 4, chunks 3, copied 3, missing 1\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FixLine(c.in); got != c.want {
				t.Errorf("FixLine(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestFixVerdict(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FixVerdictIn
		want FixVerdictOut
	}{
		{"ran to the end", FixVerdictIn{Kind: "kv"}, FixVerdictOut{Record: true}},
		{"the copy failed", FixVerdictIn{Kind: "kv", HasErr: true, CopyErr: "disk"}, FixVerdictOut{Failed: "kv: disk"}},
		{"ids are missing", FixVerdictIn{Kind: "kv", Missing: 2}, FixVerdictOut{Failed: "kv: 2 chromem vectors without a row after the copy"}},
		{"the error outranks missing", FixVerdictIn{Kind: "kv", HasErr: true, CopyErr: "disk", Missing: 2}, FixVerdictOut{Failed: "kv: disk"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FixVerdict(c.in); got != c.want {
				t.Errorf("FixVerdict(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestFixRecordFailed(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FixRecordFailedIn
		want FixRecordFailedOut
	}{
		{"names the kind and the cause", FixRecordFailedIn{Kind: "exchange", Err: "locked"}, FixRecordFailedOut{Failed: "exchange: recording the copy: locked"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FixRecordFailed(c.in); got != c.want {
				t.Errorf("FixRecordFailed(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestFixSummary(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FixSummaryIn
		want FixSummaryOut
	}{
		{"nothing failed", FixSummaryIn{}, FixSummaryOut{}},
		{"one", FixSummaryIn{Failed: []string{"kv: x"}}, FixSummaryOut{Err: "not recorded as copied, the server keeps reading their chromem directory: kv: x"}},
		{"two, in order", FixSummaryIn{Failed: []string{"exchange: a", "kv: b"}}, FixSummaryOut{Err: "not recorded as copied, the server keeps reading their chromem directory: exchange: a; kv: b"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FixSummary(c.in); got != c.want {
				t.Errorf("FixSummary(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestVectorsVerdict(t *testing.T) {
	for _, c := range []struct {
		name string
		in   VectorsVerdictIn
		want VectorsVerdictOut
	}{
		{"nothing in the directories", VectorsVerdictIn{Kinds: []VecKind{{Kind: "exchange", Chunks: 5}, {Kind: "kv", Chunks: 3}}}, VectorsVerdictOut{Detail: "exchange 5, kv 3 in chunks"}},
		{"copied and unchanged", VectorsVerdictIn{Kinds: []VecKind{{Kind: "exchange", Have: 5, Copied: 5, Migrated: true, Chunks: 5}}}, VectorsVerdictOut{Detail: "exchange 5 in chunks"}},
		{"vectors never copied", VectorsVerdictIn{Kinds: []VecKind{{Kind: "exchange", Have: 4}, {Kind: "kv"}}},
			VectorsVerdictOut{Warn: "vectors not in SQLite: run chatlog doctor --fix (exchange)"}},
		{"an older binary wrote more after the copy", VectorsVerdictIn{Kinds: []VecKind{{Kind: "exchange"}, {Kind: "kv", Have: 7, Copied: 5, Migrated: true}}},
			VectorsVerdictOut{Warn: "vectors not in SQLite: run chatlog doctor --fix (kv: 7 in its chromem directory, 5 at the copy)"}},
		{"both kinds", VectorsVerdictIn{Kinds: []VecKind{{Kind: "exchange", Have: 1}, {Kind: "kv", Have: 7, Copied: 5, Migrated: true}}},
			VectorsVerdictOut{Warn: "vectors not in SQLite: run chatlog doctor --fix (exchange; kv: 7 in its chromem directory, 5 at the copy)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := VectorsVerdict(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("VectorsVerdict(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}
