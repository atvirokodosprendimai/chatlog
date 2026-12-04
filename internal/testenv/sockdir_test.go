// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package testenv

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(Main(m)) }

// The longest socket path a test makes, SockDir plus its longest file name, stays under 100 bytes (sun_path is 104 on
// macOS), whatever the system temp directory: a long one, like macOS's /var/folders/.., is passed over for /tmp.
func TestSockDirGivesAShortPath(t *testing.T) {
	p := filepath.Join(SockDir(t), "forwarded.sock") // the longest socket name the tests use
	if len(p) >= 100 {
		t.Fatalf("%s is %d bytes", p, len(p))
	}
	long := "/var/folders/zz/zyxvpxvq6csfxvn_n0000000000000/T/TestClientSendsAWalkToKVReadWalk1234567890"
	if got := sockParent(long); got != "/tmp" {
		t.Fatalf("a long temp dir: %s", got)
	}
	if got := sockParent("/tmp/x"); got != "/tmp/x" {
		t.Fatalf("a short temp dir is kept: %s", got)
	}
	// the boundary: the longest temp dir kept, and one byte more goes to /tmp
	if got := sockParent(strings.Repeat("d", SockDirMax-16)); len(got) != SockDirMax-16 {
		t.Fatalf("a temp dir of %d bytes is kept: %s", SockDirMax-16, got)
	}
	if got := sockParent(strings.Repeat("d", SockDirMax-15)); got != "/tmp" {
		t.Fatalf("a temp dir of %d bytes goes to /tmp: %s", SockDirMax-15, got)
	}
	// MkdirTemp adds a separator, the prefix "cs" and at most ten digits
	if n := SockDirMax - 16 + len("/cs") + 10 + len(filepath.Base(p)) + 1; n >= 100 {
		t.Fatalf("the longest parent kept still gives %d bytes", n)
	}
}

// sockName matches a socket file name in Go source, in a quoted or a raw string; built from parts so this file does not match
// itself.
var sockName = regexp.MustCompile(`\.so` + "ck[\"`]")

// badSockLines returns the lines of a test file that name a socket path not made in a SockDir directory. A line is good when
// it, or one of the two lines above it (a Join split over lines), calls SockDir or joins onto a variable assigned from SockDir
// in the same function; a line that names t.TempDir is bad whatever else it holds.
func badSockLines(src string) []int {
	assign := regexp.MustCompile(`(\w+)\s*:?=\s*(testenv\.)?SockDir\(`)
	join := regexp.MustCompile(`filepath\.Join\(\s*(\w+)\s*,`)
	lines := strings.Split(src, "\n")
	vars := map[string]bool{}
	var bad []int
	for i, line := range lines {
		if strings.HasPrefix(line, "func ") {
			vars = map[string]bool{} // a variable counts only in the function that assigned it
		}
		for _, m := range assign.FindAllStringSubmatch(line, -1) {
			vars[m[1]] = true
		}
		if !sockName.MatchString(line) {
			continue
		}
		window := strings.Join(lines[max(0, i-2):i+1], "\n")
		ok := !strings.Contains(line, "TempDir(") && strings.Contains(window, "SockDir(")
		for _, m := range join.FindAllStringSubmatch(window, -1) {
			ok = ok || (vars[m[1]] && !strings.Contains(line, "TempDir("))
		}
		if !ok {
			bad = append(bad, i+1)
		}
	}
	return bad
}

// Every unix socket path in the repository's tests is made in a SockDir directory, never under t.TempDir (or anything
// else that can be long): the class behind the macOS CI red of 2026-12-04.
func TestEverySocketPathOfTheTestsIsInASockDir(t *testing.T) {
	for _, c := range []struct {
		src string
		bad int
	}{
		{"\tsock := filepath.Join(t.TempDir(), \"old" + ".sock\")", 1},
		{"\tdir := t.TempDir()\n\tsock := filepath.Join(dir, \"s" + ".sock\")", 1},
		{"\tsock := filepath.Join(h.dir, \"s" + ".sock\")", 1},
		{"\tsock := filepath.Join(testenv.SockDir(t), \"s" + ".sock\")", 0},
		{"\tdir := testenv.SockDir(t)\n\ta, b := filepath.Join(dir, \"a" + ".sock\"), filepath.Join(dir, \"b" + ".sock\")", 0},
		{"func A() {\n\tdir := testenv.SockDir(t)\n}\nfunc B() {\n\tdir := t.TempDir()\n\tsock := filepath.Join(dir, \"s" + ".sock\")\n}", 1},
		{"\tsock := filepath.Join(\n\t\ttestenv.SockDir(t),\n\t\t\"s" + ".sock\")", 0},
		{"\tsock := filepath.Join(t.TempDir(), `s.so" + "ck`)", 1},
		{"\ta, b := filepath.Join(testenv.SockDir(t), \"a" + ".sock\"), filepath.Join(t.TempDir(), \"b" + ".sock\")", 1},
	} {
		if got := badSockLines(c.src); len(got) != c.bad {
			t.Errorf("%q: bad lines %v, want %d", c.src, got, c.bad)
		}
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if sockName.Match(b) {
			seen[filepath.Base(p)] = true
		}
		for _, n := range badSockLines(string(b)) {
			t.Errorf("%s:%d: a unix socket path outside testenv.SockDir (t.TempDir is too long on macOS)", p, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"kv_test.go", "relay_test.go", "revive_test.go", "rollback_test.go", "project_test.go"} {
		if !seen[f] {
			t.Errorf("the walk did not see %s, a test that names a socket: is it looking at the repository?", f)
		}
	}
}
