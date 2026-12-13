// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// NewIn is a session to start: Name, the directory it runs in, the program and its arguments, the environment added to
// the caller's.
type NewIn struct {
	Name string
	Dir  string
	Argv []string
	Env  map[string]string
}

// AttachIn is the session to put the terminal on; Inside says the caller already runs in tmux ($TMUX set).
type AttachIn struct {
	Name   string
	Inside bool
}

// Line is one line to type: after a pause from the line before (the first: from the call).
type Line struct {
	After time.Duration
	Text  string
}

// TypeIn is where to type (a pane id such as %7, or =NAME for a session's active pane) and what.
type TypeIn struct {
	Target string
	Lines  []Line
}

// CheckType says what in TypeIn tmux could not type as given, nil when nothing.
func CheckType(in TypeIn) error {
	if in.Target == "" && len(in.Lines) > 0 {
		return errors.New("typing: no target pane or session")
	}
	for _, l := range in.Lines {
		if strings.HasSuffix(l.Text, ";") || strings.ContainsAny(l.Text, "\n\r") {
			return fmt.Errorf("typing %q: a line may not end in ; or hold a line break", l.Text)
		}
	}
	return nil
}

// TypeArgs are the arguments of `sh` that type in: `-c SCRIPT sh TMUX TARGET TEXT1 TEXT2...`. The script sleeps each
// pause and types each line literally (send-keys -l), then Enter, each step only when the one before worked. The texts
// are arguments, never part of the script, so no text is read by a shell.
func TypeArgs(tmux string, in TypeIn) []string {
	var steps []string
	args := []string{"-c", "", "sh", tmux, in.Target}
	for i, l := range in.Lines {
		steps = append(steps, "sleep "+strconv.FormatFloat(l.After.Seconds(), 'f', 3, 64),
			fmt.Sprintf(`"$1" send-keys -t "$2" -l -- "$%d"`, i+3), `"$1" send-keys -t "$2" Enter`)
		args = append(args, l.Text)
	}
	args[1] = strings.Join(steps, " && ")
	return args
}

// noSession is what tmux 3.x prints on stderr, exit 1, when the session or the server is not there.
var noSession = []string{"can't find session", "no server running", "error connecting to"}

// NoSession says whether tmux's stderr is its answer "that session or its server is not there".
func NoSession(stderr string) bool {
	for _, s := range noSession {
		if strings.Contains(stderr, s) {
			return true
		}
	}
	return false
}

// ShellLine is the shell command tmux runs for a session: `exec env K=V... PROGRAM ARGS...`, each word quoted, the
// variables in key order (the same input gives the same line).
func ShellLine(argv []string, env map[string]string) string {
	words := []string{"exec"}
	if len(env) > 0 {
		words = append(words, "env")
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			words = append(words, quote(k+"="+env[k]))
		}
	}
	for _, a := range argv {
		words = append(words, quote(a))
	}
	return strings.Join(words, " ")
}

// quote is s as one POSIX shell word: bare when it holds only safe characters, else in single quotes.
func quote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./_-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
