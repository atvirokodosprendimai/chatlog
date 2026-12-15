// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
)

// RolesSaidIn is one read of the role and text notes: why it failed ("" when it worked) and the resolver's warnings.
type RolesSaidIn struct {
	Failed   string
	Warnings []string
}

// RolesSaidOut is the line to say on stderr ("" when there is nothing to say) and whether every role reads its default.
type RolesSaidOut struct {
	Said     string
	Defaults bool
}

// RolesSaid is a read's verdict: a failed read gives every role and text its default and says so; a note the resolver
// could not use is said as a warning.
func RolesSaid(in RolesSaidIn) RolesSaidOut {
	if in.Failed != "" {
		return RolesSaidOut{Defaults: true, Said: "chatlog: the system/ notes were not read (" + in.Failed + "): every role and text reads its default"}
	}
	if len(in.Warnings) > 0 {
		return RolesSaidOut{Said: "chatlog: warning: " + strings.Join(in.Warnings, "; ")}
	}
	return RolesSaidOut{}
}

// What lockStep says to do next.
const (
	LockFailRead = "fail-read" // the read of the live values failed: report both errors
	LockRetry    = "retry"     // the note was deleted between the write and the read: write once more
	LockAlready  = "already"   // every live value is the lock value
	LockKeepErr  = "keep-err"  // several live values: the first refusal stands
	LockReplace  = "replace"   // one other live value: replace it under the condition that it still holds
)

// LockStepIn is what `chatlog kv lock` read after its if-absent write was refused: whether the read failed, the live
// values of the key, and the lock value.
type LockStepIn struct {
	ReadFailed bool
	Vals       []string
	Value      string
}

// LockStepOut is the next step, one of the Lock constants.
type LockStepOut struct{ Step string }

// LockStep decides what a refused lock write does next.
func LockStep(in LockStepIn) LockStepOut {
	switch {
	case in.ReadFailed:
		return LockStepOut{Step: LockFailRead}
	case len(in.Vals) == 0:
		return LockStepOut{Step: LockRetry}
	case allEqual(in.Vals, in.Value):
		return LockStepOut{Step: LockAlready}
	case len(in.Vals) > 1:
		return LockStepOut{Step: LockKeepErr}
	}
	return LockStepOut{Step: LockReplace}
}

func allEqual(vals []string, v string) bool {
	for _, x := range vals {
		if x != v {
			return false
		}
	}
	return true
}

// LockTextIn names a message of kv lock/unlock: Kind is locked, already, unlocked or not-locked; P the prefix, Key the
// lock note, Value the lock value.
type LockTextIn struct{ Kind, P, Key, Value string }

// LockTextOut is the message.
type LockTextOut struct{ Text string }

// LockText is the line `chatlog kv lock|unlock` prints, or the text of its refusal (not-locked).
func LockText(in LockTextIn) LockTextOut {
	switch in.Kind {
	case "locked":
		return LockTextOut{Text: "locked " + in.P + ": " + in.Key + " = " + in.Value}
	case "already":
		return LockTextOut{Text: in.P + " is already locked (" + in.Key + ")"}
	case "unlocked":
		return LockTextOut{Text: "unlocked " + in.P + " (" + in.Key + " deleted; its history stays)"}
	case "not-locked":
		return LockTextOut{Text: in.P + " is not locked: no " + in.Key + " = " + in.Value}
	}
	return LockTextOut{}
}

// DescribeProjectIn is what describeProject found: the directory's identity (key, root, whether CHATLOG_PROJECT named
// it), the resolved whole key, its short form and its aliases.
type DescribeProjectIn struct {
	IDKey, IDRoot string
	IDEnv         bool
	Key, Short    string
	Names         []string
}

// DescribeProjectOut is the line `chatlog project` prints.
type DescribeProjectOut struct{ Text string }

// DescribeProject says which project a directory is and how that was found.
func DescribeProject(in DescribeProjectIn) DescribeProjectOut {
	shown := in.Short
	if len(in.Names) > 0 {
		shown += " " + strings.Join(in.Names, " ")
	}
	via := "the repository's root commit, from " + in.IDRoot
	switch {
	case in.IDEnv:
		via = "CHATLOG_PROJECT"
	case strings.HasPrefix(in.IDKey, "path:"):
		via = "the path: no repository with a commit at " + in.IDRoot
	case in.IDKey == "unknown":
		via = "no directory known"
	}
	return DescribeProjectOut{Text: fmt.Sprintf("%s (key %s, found by %s)", shown, in.Key, via)}
}

// DoctorLineIn is one check's result: its name, detail when it passed, the error text when it did not (HasErr), and
// whether the error is a warning (Warn) or the check is only informative (Info).
type DoctorLineIn struct {
	Name, Detail, Err string
	HasErr            bool
	Warn, Info        bool
}

// DoctorLineOut is the line to print (newline included) and how it counts.
type DoctorLineOut struct {
	Line           string
	Failed, Warned bool
}

// DoctorLine is the report line of one check: ok, WARN (counted), note (an informative failure, not counted) or FAIL.
func DoctorLine(in DoctorLineIn) DoctorLineOut {
	switch {
	case !in.HasErr:
		return DoctorLineOut{Line: fmt.Sprintf("ok    %s: %s\n", in.Name, in.Detail)}
	case in.Warn:
		return DoctorLineOut{Line: fmt.Sprintf("WARN  %s: %v\n", in.Name, in.Err), Warned: true}
	case in.Info:
		return DoctorLineOut{Line: fmt.Sprintf("note  %s: %v\n", in.Name, in.Err)}
	}
	return DoctorLineOut{Line: fmt.Sprintf("FAIL  %s: %v\n", in.Name, in.Err), Failed: true}
}

// DoctorSummaryIn counts the failed and warned checks.
type DoctorSummaryIn struct{ Failed, Warned int }

// DoctorSummaryOut is the refusal that ends the report ("" when every check passed).
type DoctorSummaryOut struct{ Err string }

// DoctorSummary is the error of a doctor run that had a failure or a warning.
func DoctorSummary(in DoctorSummaryIn) DoctorSummaryOut {
	if in.Failed > 0 || in.Warned > 0 {
		return DoctorSummaryOut{Err: fmt.Sprintf("%d check(s) failed, %d warned", in.Failed, in.Warned)}
	}
	return DoctorSummaryOut{}
}

// CellarBinIn is the binaries the settings run.
type CellarBinIn struct{ Bins []string }

// CellarBinOut is the first one inside a versioned Homebrew dir ("" when none is), and the refusal text for it.
type CellarBinOut struct{ Bin, Err string }

// CellarBin finds a settings binary inside a Homebrew Cellar dir, which the next upgrade deletes.
func CellarBin(in CellarBinIn) CellarBinOut {
	for _, b := range in.Bins {
		if strings.Contains(b, "/Cellar/") {
			return CellarBinOut{Bin: b, Err: fmt.Sprintf("the settings run %s, inside a versioned Homebrew dir that the next upgrade deletes: run chatlog install --bin $(brew --prefix)/bin/chatlog", b)}
		}
	}
	return CellarBinOut{}
}

// BacklogIn is how many transcripts there are, how many are not fully read (Behind of them) and the unread bytes.
type BacklogIn struct {
	Files, Behind int
	Bytes         int64
}

// BacklogOut is the detail of a fully read history, or the text of the refusal.
type BacklogOut struct{ Detail, Err string }

// Backlog says how much of the existing transcripts the history has not read yet.
func Backlog(in BacklogIn) BacklogOut {
	if in.Behind > 0 {
		return BacklogOut{Err: fmt.Sprintf("%d of %d transcripts not fully read (%d MB): run chatlog ingest --all, or let the server catch up", in.Behind, in.Files, in.Bytes>>20)}
	}
	return BacklogOut{Detail: fmt.Sprintf("all %d transcripts read", in.Files)}
}
