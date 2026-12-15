// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain holds the pure checks of the repo-level guard tests: text in, findings out, no file or git access.
// The root tests read the tracked files and feed them here.
package domain

import (
	"regexp"
	"strings"
)

// LeaksIn is one file: its name (empty when only text is checked) and its text.
type LeaksIn struct {
	Name string
	Text string
}

// Hit is one finding. Line is 1-based; 0 means the file name.
type Hit struct {
	Line  int
	Kind  string
	Match string
}

// LeaksOut is every hit of one input, the name first, then the lines in order.
type LeaksOut struct {
	Hits []Hit
}

// madeUpHomes are the user names a home path in a tracked file may carry: made-up placeholders only, matched as
// written. A real account name in a path is a leak of whoever wrote it.
var madeUpHomes = map[string]bool{"user": true, "u": true, "alice": true}

var (
	homePath = regexp.MustCompile(`(?:/Users|/home)/([A-Za-z0-9_.-]+)/`)
	// personDate is a person marker followed by a date: a dated quote of somebody.
	personDate = regexp.MustCompile(`\b(M|[Tt]he owner)\s+(20\d\d-)?[01]\d-[0-3]\d\b`)
	// cjkKey is a key literal whose segment after a slash is an ideograph: such keys come from a real store.
	// An ideograph in prose, not after a key prefix, is not a hit.
	cjkKey = regexp.MustCompile(`[a-z]+/\p{Han}`)
)

// leaksOf is what one piece of text (a name or a line) holds, as hits with the given line.
func leaksOf(s string, line int) []Hit {
	var out []Hit
	for _, m := range homePath.FindAllStringSubmatch(s, -1) {
		if !madeUpHomes[m[1]] {
			out = append(out, Hit{line, "home-path", m[0]})
		}
	}
	if m := personDate.FindString(s); m != "" {
		out = append(out, Hit{line, "person-date", m})
	}
	if m := cjkKey.FindString(s); m != "" {
		out = append(out, Hit{line, "cjk-key", m})
	}
	return out
}

// Leaks is the pure T: what in a file name and its text must not be in a public repo.
func Leaks(in LeaksIn) LeaksOut {
	out := LeaksOut{Hits: leaksOf(in.Name, 0)}
	for i, line := range strings.Split(in.Text, "\n") {
		out.Hits = append(out.Hits, leaksOf(line, i+1)...)
	}
	return out
}
