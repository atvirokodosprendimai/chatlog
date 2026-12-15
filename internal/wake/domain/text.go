// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"unicode/utf8"
)

// ExpandIn is a listed path and the home and working directories the shell read.
type ExpandIn struct{ Path, Home, Pwd string }

// ExpandOut is the path made.
type ExpandOut struct{ Path string }

// Expand makes a listed path: a leading ~ and the whole variables $HOME, ${HOME} are home, $PWD, ${PWD} the working
// directory. Nothing else is expanded (a note must not read the environment): another $NAME stays as written; with no
// home a ~ and $HOME stay too.
func Expand(in ExpandIn) ExpandOut {
	p, home := in.Path, in.Home
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		p = home + p[1:]
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] != '$' {
			b.WriteByte(p[i])
			continue
		}
		name, n := varAt(p[i+1:])
		switch {
		case name == "HOME" && home != "":
			b.WriteString(home)
		case name == "PWD":
			b.WriteString(in.Pwd)
		default:
			b.WriteByte('$')
			continue
		}
		i += n
	}
	return ExpandOut{Path: b.String()}
}

// varAt reads a variable name at the start of s, NAME or {NAME}, and the bytes it takes; "" when there is none.
func varAt(s string) (string, int) {
	if strings.HasPrefix(s, "{") {
		if end := strings.IndexByte(s, '}'); end > 0 {
			return s[1:end], end + 1
		}
		return "", 0
	}
	n := 0
	for n < len(s) && (s[n] == '_' || s[n] >= '0' && s[n] <= '9' || s[n] >= 'a' && s[n] <= 'z' || s[n] >= 'A' && s[n] <= 'Z') {
		n++
	}
	return s[:n], n
}

// PaginateIn is the text and the most bytes of a page; zero or below keeps the whole text as one page.
type PaginateIn struct {
	Text string
	Max  int
}

// PaginateOut is the pages; their join is the text.
type PaginateOut struct{ Pages []string }

// Paginate cuts the text into pages of at most Max bytes, at line ends; a line longer than a page is cut on a rune
// boundary.
func Paginate(in PaginateIn) PaginateOut {
	var pages []string
	s, max := in.Text, in.Max
	for len(s) > 0 {
		if max <= 0 || len(s) <= max {
			pages = append(pages, s)
			break
		}
		cut := strings.LastIndexByte(s[:max], '\n') + 1
		if cut == 0 {
			cut = max
			for cut > 0 && !utf8.RuneStart(s[cut]) {
				cut--
			}
			if cut == 0 {
				cut = max
			}
		}
		pages = append(pages, s[:cut])
		s = s[cut:]
	}
	return PaginateOut{Pages: pages}
}

// CutAtLineIn is a text and Max (the bytes kept at most); a text not longer than Max is kept whole, Max below zero keeps none.
type CutAtLineIn struct {
	Text string
	Max  int
}

// CutAtLineOut is the cut text.
type CutAtLineOut struct{ Text string }

// CutAtLine is the first Max bytes of the text (which is longer), ended at the last line end in them, else at a rune's
// start.
func CutAtLine(in CutAtLineIn) CutAtLineOut {
	s, max := in.Text, in.Max
	if max < 0 {
		return CutAtLineOut{}
	}
	if len(s) <= max {
		return CutAtLineOut{Text: s}
	}
	if i := strings.LastIndexByte(s[:max], '\n'); i >= 0 {
		return CutAtLineOut{Text: s[:i+1]}
	}
	k := max
	for k > 0 && !utf8.RuneStart(s[k]) {
		k--
	}
	return CutAtLineOut{Text: s[:k]}
}
