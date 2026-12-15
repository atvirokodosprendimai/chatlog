// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package chatlog

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/repocheck/domain"
)

// The leak check is an ETL step: domain.Leaks turns one input (a file name and its text) into one output (the hits),
// with no file or git access (internal/repocheck/domain holds it and its table test). TestNoPrivateData feeds it
// every tracked file of the tree.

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
		in := domain.LeaksIn{Name: f}
		if bytes.IndexByte(b, 0) < 0 { // a binary file is checked by name only
			in.Text = string(b)
		}
		for _, h := range domain.Leaks(in).Hits {
			t.Errorf("%s:%d: %s: %s", f, h.Line, h.Kind, h.Match)
		}
	}
}
