// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain holds the pure decisions of testenv: which parent directory a test's unix sockets go in, and which lines
// of a test file name a socket path not made in a SockDir directory. Values in, values out; the os calls stay in testenv.
package domain

import (
	"regexp"
	"strings"
)

// SockParentIn is what SockParent decides on: the system temp directory, the longest directory SockDir may return and the
// directory used when the temp directory is too long.
type SockParentIn struct {
	Tmp      string
	Max      int
	Fallback string
}

// SockParentOut is the directory SockDir makes its own directory in.
type SockParentOut struct {
	Dir string
}

// SockParent returns Tmp when a directory made in it stays within Max (MkdirTemp adds a separator, the prefix and up to ten
// digits: 16 bytes), else Fallback.
func SockParent(in SockParentIn) SockParentOut {
	if len(in.Tmp) > in.Max-16 {
		return SockParentOut{Dir: in.Fallback}
	}
	return SockParentOut{Dir: in.Tmp}
}

// SockName matches a socket file name in Go source, in a quoted or a raw string; built from parts so this file does not match
// itself.
var SockName = regexp.MustCompile(`\.so` + "ck[\"`]")

var (
	sockAssign = regexp.MustCompile(`(\w+)\s*:?=\s*(testenv\.)?SockDir\(`)
	sockJoin   = regexp.MustCompile(`filepath\.Join\(\s*(\w+)\s*,`)
)

// BadSockLinesIn is the source of one test file.
type BadSockLinesIn struct {
	Src string
}

// BadSockLinesOut holds the 1-based line numbers that name a socket path not made in a SockDir directory.
type BadSockLinesOut struct {
	Lines []int
}

// BadSockLines returns the lines of a test file that name a socket path not made in a SockDir directory. A line is good when
// it, or one of the two lines above it (a Join split over lines), calls SockDir or joins onto a variable assigned from SockDir
// in the same function; a line that names t.TempDir is bad whatever else it holds.
func BadSockLines(in BadSockLinesIn) BadSockLinesOut {
	lines := strings.Split(in.Src, "\n")
	vars := map[string]bool{}
	var bad []int
	for i, line := range lines {
		if strings.HasPrefix(line, "func ") {
			vars = map[string]bool{} // a variable counts only in the function that assigned it
		}
		for _, m := range sockAssign.FindAllStringSubmatch(line, -1) {
			vars[m[1]] = true
		}
		if !SockName.MatchString(line) {
			continue
		}
		window := strings.Join(lines[max(0, i-2):i+1], "\n")
		ok := !strings.Contains(line, "TempDir(") && strings.Contains(window, "SockDir(")
		for _, m := range sockJoin.FindAllStringSubmatch(window, -1) {
			ok = ok || (vars[m[1]] && !strings.Contains(line, "TempDir("))
		}
		if !ok {
			bad = append(bad, i+1)
		}
	}
	return BadSockLinesOut{Lines: bad}
}
