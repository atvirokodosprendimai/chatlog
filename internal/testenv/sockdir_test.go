// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package testenv

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/testenv/domain"
)

func TestMain(m *testing.M) { os.Exit(Main(m)) }

// The longest socket path a test makes, SockDir plus its longest file name, stays under 100 bytes (sun_path is 104 on
// macOS), whatever the system temp directory: a long one, like macOS's /var/folders/.., is passed over for /tmp.
func TestSockDirGivesAShortPath(t *testing.T) {
	p := filepath.Join(SockDir(t), "forwarded.sock") // the longest socket name the tests use
	if len(p) >= 100 {
		t.Fatalf("%s is %d bytes", p, len(p))
	}
	// MkdirTemp adds a separator, the prefix "cs" and at most ten digits
	if n := SockDirMax - 16 + len("/cs") + 10 + len(filepath.Base(p)) + 1; n >= 100 {
		t.Fatalf("the longest parent kept still gives %d bytes", n)
	}
}

// Every unix socket path in the repository's tests is made in a SockDir directory, never under t.TempDir (or anything
// else that can be long): the class behind the macOS CI red of 2026-12-04.
func TestEverySocketPathOfTheTestsIsInASockDir(t *testing.T) {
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
		if domain.SockName.Match(b) {
			seen[filepath.Base(p)] = true
		}
		for _, n := range domain.BadSockLines(domain.BadSockLinesIn{Src: string(b)}).Lines {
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
