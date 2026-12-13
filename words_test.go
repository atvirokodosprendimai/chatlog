// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package chatlog

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The leak check is an ETL step: leaks turns one input (a file name and its text) into one output (the hits),
// with no file or git access. TestLeaks compares it with wanted outputs; TestNoPrivateData feeds it every
// tracked file of the tree.

// leaksIn is one file: its name (empty when only text is checked) and its text.
type leaksIn struct {
	Name string
	Text string
}

// leakHit is one finding. Line is 1-based; 0 means the file name.
type leakHit struct {
	Line  int
	Kind  string
	Match string
}

// leaksOut is every hit of one input, the name first, then the lines in order.
type leaksOut struct {
	Hits []leakHit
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
func leaksOf(s string, line int) []leakHit {
	var out []leakHit
	for _, m := range homePath.FindAllStringSubmatch(s, -1) {
		if !madeUpHomes[m[1]] {
			out = append(out, leakHit{line, "home-path", m[0]})
		}
	}
	if m := personDate.FindString(s); m != "" {
		out = append(out, leakHit{line, "person-date", m})
	}
	if m := cjkKey.FindString(s); m != "" {
		out = append(out, leakHit{line, "cjk-key", m})
	}
	return out
}

// leaks is the pure T: what in a file name and its text must not be in a public repo.
func leaks(in leaksIn) leaksOut {
	out := leaksOut{Hits: leaksOf(in.Name, 0)}
	for i, line := range strings.Split(in.Text, "\n") {
		out.Hits = append(out.Hits, leaksOf(line, i+1)...)
	}
	return out
}

// TestLeaks is the unit test of leaks: an input, the output wanted. The bad samples are built from parts, so the
// tree scan does not flag this file.
func TestLeaks(t *testing.T) {
	han := string(rune(0x5408)) // an ideograph
	who := "own" + "er"         // the role word, built from parts like the other samples
	for _, c := range []struct {
		name string
		in   leaksIn
		want leaksOut
	}{
		{"home path outside the allowlist", leaksIn{Name: "notes.txt", Text: "cd /home/" + "zed/proj"},
			leaksOut{[]leakHit{{1, "home-path", "/home/" + "zed/"}}}},
		{"allowlisted home paths", leaksIn{Name: "notes.txt", Text: "cd /home/user/proj, /home/u/x and /Users/alice/x"}, leaksOut{}},
		{"an allowlisted name in another case is not allowlisted", leaksIn{Name: "notes.txt", Text: "cd /home/" + "User/proj"},
			leaksOut{[]leakHit{{1, "home-path", "/home/" + "User/"}}}},
		{"hit on the second line", leaksIn{Name: "notes.txt", Text: "first line\nsecond /Users/" + "zed/x here"},
			leaksOut{[]leakHit{{2, "home-path", "/Users/" + "zed/"}}}},
		{"person and date", leaksIn{Name: "notes.txt", Text: "M" + " 2026-01-02 said x"},
			leaksOut{[]leakHit{{1, "person-date", "M" + " 2026-01-02"}}}},
		{"the owner and a date", leaksIn{Name: "notes.txt", Text: "as the " + who + " 01-02 wrote"},
			leaksOut{[]leakHit{{1, "person-date", "the " + who + " 01-02"}}}},
		{"The owner, capitalised", leaksIn{Name: "notes.txt", Text: "The " + who + " 2026-01-02 wrote"},
			leaksOut{[]leakHit{{1, "person-date", "The " + who + " 2026-01-02"}}}},
		{"date without a person, person without a date", leaksIn{Name: "notes.txt", Text: "released 2026-01-02\nM said hello"}, leaksOut{}},
		{"ideograph after a key prefix", leaksIn{Name: "notes.txt", Text: "write sit/" + han + "/done now"},
			leaksOut{[]leakHit{{1, "cjk-key", "sit/" + han}}}},
		{"ideograph in prose is not a key", leaksIn{Name: "notes.txt", Text: "a word " + han + " in prose"}, leaksOut{}},
		{"file name that leaks", leaksIn{Name: "backup/home/" + "zed/notes.md"},
			leaksOut{[]leakHit{{0, "home-path", "/home/" + "zed/"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := leaks(c.in); !slices.Equal(got.Hits, c.want.Hits) {
				t.Errorf("hits %+v, want %+v", got.Hits, c.want.Hits)
			}
		})
	}
}

// trackedFiles lists the files git tracks: the one place the tree scan leaves the pure function.
func trackedFiles(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Fatalf("git ls-files failed: the check must see the tracked files: %v", err)
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	if len(files) < 10 {
		t.Fatalf("git ls-files listed %d files: the check would prove nothing", len(files))
	}
	return files
}

// TestNoPrivateData feeds every tracked file (name and text) to leaks: the package is general, so no real
// account path, no dated quote of a person and no key copied from a real store.
func TestNoPrivateData(t *testing.T) {
	for _, f := range trackedFiles(t) {
		b, err := os.ReadFile(f)
		if os.IsNotExist(err) {
			continue // deleted in the work tree, not yet committed
		}
		if err != nil {
			t.Fatal(err)
		}
		in := leaksIn{Name: f}
		if bytes.IndexByte(b, 0) < 0 { // a binary file is checked by name only
			in.Text = string(b)
		}
		for _, h := range leaks(in).Hits {
			t.Errorf("%s:%d: %s: %s", f, h.Line, h.Kind, h.Match)
		}
	}
}
