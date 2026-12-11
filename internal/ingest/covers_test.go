// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Covers says yes only to a regular file that one source's own patterns (the ones Files globs) list; a path is judged
// by where it leads, so a symlink or a .. inside a source that points out of it is not covered.
func TestCovers(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "projects")
	out := filepath.Join(root, "elsewhere")
	write := func(p string) string {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	session := write(filepath.Join(src, "proj", "s1.jsonl"))
	sub := write(filepath.Join(src, "proj", "s1", "subagents", "a1.jsonl"))
	deep := write(filepath.Join(src, "proj", "x", "s1.jsonl"))
	other := write(filepath.Join(out, "s1.jsonl"))
	globbed := write(filepath.Join(out, "g", "t.jsonl"))
	glob := filepath.Join(out, "g", "*.jsonl")
	link := filepath.Join(src, "proj", "link.jsonl")
	srcLink := filepath.Join(root, "projects-link")
	fifo := filepath.Join(src, "proj", "fifo.jsonl")
	dirLike := filepath.Join(src, "proj", "dir.jsonl")
	if err := errorsOf(os.Symlink(other, link), os.Symlink(src, srcLink), syscall.Mkfifo(fifo, 0o600), os.Mkdir(dirLike, 0o700)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		sources []string
		path    string
		want    bool
	}{
		{"a session under a dir source", []string{src}, session, true},
		{"a subagent's transcript under a dir source", []string{src}, sub, true},
		{"a dir source named through a symlink", []string{srcLink}, session, true},
		{"a path through a symlinked source", []string{src}, filepath.Join(srcLink, "proj", "s1.jsonl"), true},
		{"deeper than a dir source's patterns", []string{src}, deep, false},
		{"a glob source", []string{glob}, globbed, true},
		{"a file source", []string{other}, other, true},
		{"outside every source", []string{src, glob}, other, false},
		{"a .. leading out of the source", []string{src}, filepath.Join(src, "proj", "..", "..", "elsewhere", "s1.jsonl"), false},
		{"a symlink inside the source pointing outside", []string{src}, link, false},
		{"a FIFO", []string{src}, fifo, false},
		{"a directory", []string{src}, dirLike, false},
		{"a missing file", []string{src}, filepath.Join(src, "proj", "none.jsonl"), false},
		{"no sources", nil, session, false},
		{"an empty path", []string{src}, "", false},
	} {
		if got := Covers(c.sources, c.path); got != c.want {
			t.Errorf("%s: Covers(%q, %q) = %v, want %v", c.name, c.sources, c.path, got, c.want)
		}
	}
}

// errorsOf is the first error of errs.
func errorsOf(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
