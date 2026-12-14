// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of internal/project: which key and name a project gets from facts the shell hands in
// (the override word, the cleaned path, what the cache, the memo and git said). It touches no disk, no environment, no
// process and no clock: the shell reads those and passes the answers in.
package domain

import (
	"path"
	"regexp"
	"strings"
	"time"
)

// ID is a project as a call names it.
type ID struct {
	Key  string // the root commit's sha; "path:<root>" without a repository; the CHATLOG_PROJECT value as given
	Name string // the base name of the root: the alias first seen
	Root string // the repository root, or the cwd without a repository; "" for an override
	Env  bool   // Key is the CHATLOG_PROJECT value: it may be an alias or a short sha, for the store to resolve
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// failedWindow is how long a git failure for a root is remembered.
const failedWindow = time.Minute

type ShortIn struct{ Key string }
type ShortOut struct{ Text string }

// Short is a key as people read it: [526abcd] for a sha, the key itself otherwise.
func Short(in ShortIn) ShortOut {
	if shaRE.MatchString(in.Key) {
		return ShortOut{Text: "[" + in.Key[:7] + "]"}
	}
	return ShortOut{Text: in.Key}
}

type IsShaIn struct{ S string }
type IsShaOut struct{ Sha bool }

// IsSha says whether S is a whole root commit sha.
func IsSha(in IsShaIn) IsShaOut { return IsShaOut{Sha: shaRE.MatchString(in.S)} }

type OverrideIn struct{ Value string } // the CHATLOG_PROJECT value as read
type OverrideOut struct {
	Set bool
	ID  ID
}

// Override is the project a non-blank CHATLOG_PROJECT names, as given and left for the store to resolve.
func Override(in OverrideIn) OverrideOut {
	p := strings.TrimSpace(in.Value)
	if p == "" {
		return OverrideOut{}
	}
	return OverrideOut{Set: true, ID: ID{Key: p, Name: p, Env: true}}
}

type OriginIn struct{ Cwd string }
type OriginOut struct {
	Unknown bool
	ID      ID // the "unknown" project when Unknown
}

// Origin answers for a call that has no directory at all.
func Origin(in OriginIn) OriginOut {
	if in.Cwd == "" {
		return OriginOut{Unknown: true, ID: ID{Key: "unknown", Name: "unknown"}}
	}
	return OriginOut{}
}

type AncestorsIn struct{ Cwd string }
type AncestorsOut struct {
	Cwd  string   // Cwd cleaned: what the root is when no directory holds a repository
	Dirs []string // Cwd, then each parent up to the top: the shell takes the first that holds a .git
}

// Ancestors lists the directories at and above Cwd, nearest first.
func Ancestors(in AncestorsIn) AncestorsOut {
	cwd := path.Clean(in.Cwd)
	out := AncestorsOut{Cwd: cwd}
	for dir := cwd; ; {
		out.Dirs = append(out.Dirs, dir)
		parent := path.Dir(dir)
		if parent == dir {
			return out
		}
		dir = parent
	}
}

type NamedIn struct{ Root string }
type NamedOut struct{ ID ID }

// Named is the project of a root by its path: the key "path:<root>" and the base name.
func Named(in NamedIn) NamedOut {
	return NamedOut{ID: ID{Key: "path:" + in.Root, Name: path.Base(in.Root), Root: in.Root}}
}

// Source says where Plan took the key from.
type Source string

const (
	SourceCache  Source = "cache"  // the cache held the root's key: the shell remembers it in the memo
	SourceMemo   Source = "memo"   // this process learned it from git
	SourceFailed Source = "failed" // git failed a moment ago: the path key stands, git is not asked
	SourceGit    Source = "git"    // nothing knew it: the shell asks git; the path key stands until it answers
)

type PlanIn struct {
	Root      string
	CacheKey  string // the cache's key for Root, when CacheOK
	CacheOK   bool
	MemoKey   string // the memo's key for Root, when MemoOK
	MemoOK    bool
	Failed    bool          // git failed to name Root's root commit at some time
	FailedFor time.Duration // how long ago
}
type PlanOut struct {
	Key    string
	Source Source
}

// Plan picks the key of a root: the cache before the memo (a key this process learned from git never stands in for the
// recorded one), the memo before git, and no new git call within a minute of a failure.
func Plan(in PlanIn) PlanOut {
	switch {
	case in.CacheOK:
		return PlanOut{Key: in.CacheKey, Source: SourceCache}
	case in.MemoOK:
		return PlanOut{Key: in.MemoKey, Source: SourceMemo}
	case in.Failed && in.FailedFor < failedWindow:
		return PlanOut{Key: "path:" + in.Root, Source: SourceFailed}
	}
	return PlanOut{Key: "path:" + in.Root, Source: SourceGit}
}

type RootCommitIn struct{ Out string } // what git rev-list printed
type RootCommitOut struct {
	Sha string
	OK  bool
}

// RootCommit is the first line of git's answer (the oldest root commit; several when histories were merged), when it is a sha.
func RootCommit(in RootCommitIn) RootCommitOut {
	first, _, _ := strings.Cut(strings.TrimSpace(in.Out), "\n")
	if !shaRE.MatchString(first) {
		return RootCommitOut{}
	}
	return RootCommitOut{Sha: first, OK: true}
}

type SettleAskIn struct {
	ID       ID
	HasCache bool
}
type SettleAskOut struct{ Ask bool }

// SettleAsk says whether the cache is worth asking for this ID: an override, an ID with no root and a missing cache are
// returned as they are.
func SettleAsk(in SettleAskIn) SettleAskOut {
	return SettleAskOut{Ask: !in.ID.Env && in.ID.Root != "" && in.HasCache}
}

type SettleIn struct {
	ID       ID
	HasCache bool
	Key      string // the cache's key for ID.Root, when Found
	Found    bool
}
type SettleOut struct{ ID ID }

// Settle gives the ID the key the cache holds for its root, when it holds a non-empty one.
func Settle(in SettleIn) SettleOut {
	id := in.ID
	if SettleAsk(SettleAskIn{ID: id, HasCache: in.HasCache}).Ask && in.Found && in.Key != "" {
		id.Key = in.Key
	}
	return SettleOut{ID: id}
}
