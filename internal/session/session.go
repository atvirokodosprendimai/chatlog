// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package session is the named Claude Code sessions (docs/session.md): a session runs in a tmux session of its own name,
// its last id is recorded so it can be resumed, and an automatic compaction can be traded for /clear and a wake from
// memory. Everything outside comes in through ports: tmux through Tmux (Real runs the binary, Fake records), the
// environment through a lookup function, the clock as a value; the state is files under Dir(dataDir).
package session

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// NameRule says what a NAME may be, for messages.
const NameRule = "letters, digits, _ -, up to 64, the first a letter or a digit (tmux makes . and : into _, so they are not taken)"

var (
	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	idRE   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	// otherRE is a character a default name does not keep.
	otherRE = regexp.MustCompile(`[^A-Za-z0-9_-]`)
)

// ValidName says whether s may name a session (and a file in Dir): NameRule.
func ValidName(s string) bool { return nameRE.MatchString(s) }

// ValidID says whether s is a session id as Claude Code writes one: a lowercase UUID.
func ValidID(s string) bool { return idRE.MatchString(s) }

// DefaultName is the name of a session started in dir: dir's last part, every character NameRule does not allow made
// -, the leading characters that are not a letter or a digit dropped, cut to 64; "claude" when nothing is left.
func DefaultName(dir string) string {
	n := dir
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	n = otherRE.ReplaceAllString(n, "-")
	n = strings.TrimLeftFunc(n, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	if len(n) > 64 {
		n = n[:64]
	}
	if n == "" {
		return "claude"
	}
	return n
}

// Dir is the state dir of the named sessions in a data dir.
func Dir(dataDir string) string { return filepath.Join(dataDir, "session") }

// IDFile is the file holding NAME's last session id; MarkerFile the compact-now marker. name must be ValidName.
func IDFile(dir, name string) string     { return filepath.Join(dir, name) }
func MarkerFile(dir, name string) string { return filepath.Join(dir, name+".compact") }

// Env looks up an environment variable; os.Getenv is the Real one, a map's lookup a Fake.
type Env func(key string) string

// RealEnv is the process's environment.
var RealEnv Env = os.Getenv

// writeWhole writes b to p through a temp file and a rename, so a reader sees the old file or the new, never half.
func writeWhole(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
