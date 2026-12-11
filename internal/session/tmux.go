// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Tmux is the one port to tmux: nothing else in chatlog runs it. Real runs the binary; Fake records the calls.
type Tmux interface {
	// SessionOf is the name of the tmux session pane (a $TMUX_PANE such as %7) is in.
	SessionOf(pane string) (string, error)
	// Has says whether a tmux session of exactly this name runs.
	Has(name string) (bool, error)
	// Kill ends the tmux session of exactly this name, with everything in it.
	Kill(name string) error
	// New starts a detached tmux session.
	New(in NewIn) error
	// Attach puts the caller's terminal on the session: attach outside tmux, switch-client inside.
	Attach(in AttachIn) error
	// TypeLater types each line, then Enter, into a target after the line's pause, from a detached process that the
	// caller does not wait for (a hook ends first; the lines come after).
	TypeLater(in TypeIn) error
}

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

// shortWait bounds every tmux call but Attach: an OS wait, so wall time (tmux answers in milliseconds).
const shortWait = 5 * time.Second

// Real runs the tmux binary.
type Real struct {
	Bin string // default "tmux"
	// The terminal Attach hands to tmux.
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

func (r Real) bin() string {
	if r.Bin != "" {
		return r.Bin
	}
	return "tmux"
}

// run is one tmux call bounded by shortWait; WaitDelay also bounds the wait for its output pipes, which a tmux server
// started by the call could otherwise hold open. A failure wraps the *exec.ExitError (%w) and names tmux's stderr.
func (r Real) run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), shortWait)
	defer cancel()
	c := exec.CommandContext(ctx, r.bin(), args...)
	c.WaitDelay = time.Second
	out, err := c.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("tmux %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (r Real) SessionOf(pane string) (string, error) {
	return r.run("display-message", "-p", "-t", pane, "#S")
}

// noSession is what tmux 3.x prints on stderr, exit 1, when the session or the server is not there.
var noSession = []string{"can't find session", "no server running", "error connecting to"}

// Has is true when the session runs, false when tmux says it or its server is not there; any other failure (a
// timeout, a tmux that cannot run) is an error, so a caller never takes "cannot tell" for "none runs".
func (r Real) Has(name string) (bool, error) {
	_, err := r.run("has-session", "-t", "="+name)
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		for _, s := range noSession {
			if strings.Contains(string(ee.Stderr), s) {
				return false, nil
			}
		}
	}
	return false, err
}

func (r Real) Kill(name string) error {
	_, err := r.run("kill-session", "-t", "="+name)
	return err
}

// New runs `tmux new-session -d -s NAME -c DIR 'exec env K=V... PROGRAM ARGS...'`: env is the portable way to give a
// session its environment (tmux's -e needs 3.0), exec leaves no shell between tmux and the program.
func (r Real) New(in NewIn) error {
	_, err := r.run("new-session", "-d", "-s", in.Name, "-c", in.Dir, ShellLine(in.Argv, in.Env))
	return err
}

func (r Real) Attach(in AttachIn) error {
	args := []string{"attach-session", "-t", "=" + in.Name}
	if in.Inside {
		args = []string{"switch-client", "-t", "=" + in.Name}
	}
	c := exec.Command(r.bin(), args...)
	c.Stdin, c.Stdout, c.Stderr = r.Stdin, r.Stdout, r.Stderr
	return c.Run()
}

// TypeLater starts `sh -c SCRIPT sh TMUX TARGET TEXT1 TEXT2...` in a session of its own (setsid), not waited for: the
// script sleeps each pause and types each line literally (send-keys -l), then Enter, each step only when the one
// before worked. The texts are arguments, never part of the script, so no text is read by a shell. A text tmux would
// read as a command separator (ending in ;) or holding a newline, and an empty target, are refused.
func (r Real) TypeLater(in TypeIn) error {
	if err := checkType(in); err != nil || len(in.Lines) == 0 {
		return err
	}
	var steps []string
	args := []string{"-c", "", "sh", r.bin(), in.Target}
	for i, l := range in.Lines {
		steps = append(steps, "sleep "+strconv.FormatFloat(l.After.Seconds(), 'f', 3, 64),
			fmt.Sprintf(`"$1" send-keys -t "$2" -l -- "$%d"`, i+3), `"$1" send-keys -t "$2" Enter`)
		args = append(args, l.Text)
	}
	args[1] = strings.Join(steps, " && ")
	c := exec.Command("sh", args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return fmt.Errorf("typing into %s: %w", in.Target, err)
	}
	return c.Process.Release()
}

// checkType says what in TypeIn tmux could not type as given, nil when nothing; Real and Fake both judge by it.
func checkType(in TypeIn) error {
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
