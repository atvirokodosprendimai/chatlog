// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// firstToolsBudget is the one deadline all the first-use runs of one call share (internal/hookon/firsttools_words.md).
// It is well inside install.HookTimeout (10 s, when Claude Code kills the whole hook, a note's deny with it) after the
// notes' own searches (recallBudget, 1.5 s), so a slow help never costs the call its hook.
const firstToolsBudget = 4 * time.Second

// firstToolsOutput is the most of one run's output kept: the text is cut to the hooks' field cap after.
const firstToolsOutput = 64 << 10

// firstToolsWait is how long the real port waits for a killed group's output to close: it kills the group this much
// before the deadline, so the wait ends inside it.
const firstToolsWait = 500 * time.Millisecond

// RunIn is one program to run for the first-use help: its argv (no shell) and the directory to run it in, "" the
// hook's own.
type RunIn struct {
	Argv     []string
	Dir      string
	Deadline time.Time // the one deadline all runs of the call share, by the hook's clock
}

// RunOut is what came of one run: stdout and stderr as one, the exit code, whether the program was not found, and
// whether the deadline cut it.
type RunOut struct {
	Output   string
	Exit     int
	NotFound bool
	Timeout  bool
}

// capped keeps the first n bytes written to it and drops the rest, so a run that prints without end costs no memory.
type capped struct {
	buf bytes.Buffer
	n   int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.n - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// RealRun runs one program for the first-use help: argv as given (no shell), stdin empty, an environment of PATH and
// HOME only, stdout and stderr as one, in its own process group, the whole group killed firstToolsWait before the
// deadline (or when ctx ends), its output waited for at most firstToolsWait after.
func RealRun(ctx context.Context, in RunIn) RunOut {
	if len(in.Argv) == 0 {
		return RunOut{NotFound: true}
	}
	if !in.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, in.Deadline.Add(-firstToolsWait))
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, in.Argv[0], in.Argv[1:]...)
	cmd.Dir = in.Dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	out := &capped{n: firstToolsOutput}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = firstToolsWait // a child that keeps the output open does not hold the hook past the deadline
	err := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // whatever came of it: a child left behind goes with the group
	}
	res := RunOut{Output: out.buf.String()}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		res.Timeout = true
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist):
		res.NotFound = true
	case errors.Is(err, exec.ErrWaitDelay):
		res.Exit = cmd.ProcessState.ExitCode() // it exited; a child kept the output open past the wait: its output stands
	case errors.As(err, &exit):
		res.Exit = exit.ExitCode()
	case err != nil:
		res.Exit = -1
	}
	return res
}

// firstTools is the first-use help of one PreToolUse call (internal/hookon/firsttools_words.md): with the registry
// prefix set and a Bash call, it reads the registry and the counts of the tools the call uses (one sum read, before any
// write of its own), writes the counter moves in one write, records a HookOn row per tool moved, runs the helps through
// the port under one shared deadline, and returns the text to add. denied: another note or a gate refused the call,
// which then counts nothing. A read or a write that fails is returned for the log and nothing is run.
func (d Deps) firstTools(ctx context.Context, in Input, denied bool) (string, error) {
	var st firstStore = d.Store
	if d.firstStore != nil {
		st = d.firstStore
	}
	return d.firstToolsWith(ctx, st, in, denied)
}

// firstStore is what the first-use help reads and writes: the store, or a test's that fails a step.
type firstStore interface {
	KVReadFull(ctx context.Context, project string, keys, prefixes []string, at time.Time, withDeleted, full bool) ([]store.KV, error)
	KVSum(ctx context.Context, in store.KVSumIn) (store.KVSumOut, error)
	KVWriteOut(ctx context.Context, p store.KVPlan) (store.KVWriteResult, error)
}

// firstToolsWith is firstTools over the store st.
func (d Deps) firstToolsWith(ctx context.Context, st firstStore, in Input, denied bool) (string, error) {
	if d.FirstTools == "" {
		return "", nil
	}
	cmd := know.BashCommand(in.ToolName, in.ToolInput)
	if cmd == "" || in.SessionID == "" {
		return "", nil
	}
	project := d.project(in)
	reg, err := st.KVReadFull(ctx, project, nil, []string{d.FirstTools}, time.Time{}, false, true)
	if err != nil {
		return "", fmt.Errorf("first tools: registry not read: %w", err)
	}
	p := hookon.Plan(hookon.PlanIn{Registry: reg, Prefix: d.FirstTools, Command: cmd, Session: in.SessionID, Agent: in.AgentID})
	var errs []error
	if len(p.Bad) > 0 {
		errs = append(errs, fmt.Errorf("first tools: notes skipped: %s", strings.Join(p.Bad, "; ")))
	}
	if len(p.Uses) == 0 {
		return "", errors.Join(errs...)
	}
	s, err := st.KVSum(ctx, store.KVSumIn{Project: project, Paths: p.Keys})
	if err != nil {
		return "", errors.Join(append(errs, fmt.Errorf("first tools: counts not read, nothing run: %w", err))...)
	}
	counts := map[string]int64{}
	for k, v := range s.Sums {
		counts[k] = v.Total
	}
	home, err := os.UserHomeDir()
	if err != nil {
		errs = append(errs, fmt.Errorf("first tools: no home directory, a ~/ path is not run: %w", err))
		home = ""
	}
	dc := hookon.Decide(hookon.DecideIn{Plan: p, Counts: counts, Denied: denied, Home: home})
	if len(dc.Moves) > 0 {
		if _, err := st.KVWriteOut(ctx, store.KVPlan{Project: project, Inc: dc.Moves}); err != nil {
			return "", errors.Join(append(errs, fmt.Errorf("first tools: counters not written, nothing run: %w", err))...)
		}
	}
	for _, r := range dc.Rows {
		errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventHookOn, Session: in.SessionID, Cwd: in.Cwd, Tool: r.Tool, Input: r.Input}))
	}
	if len(dc.Runs) == 0 {
		return "", errors.Join(errs...)
	}
	run := d.Run
	if run == nil {
		run = RealRun
	}
	dir := ""
	if st, err := os.Stat(in.Cwd); in.Cwd != "" && err == nil && st.IsDir() {
		dir = in.Cwd
	}
	deadline := d.Now().Add(firstToolsBudget) // one deadline for all the runs, by the hook's clock
	var results []hookon.Result
	for _, r := range dc.Runs {
		for _, argv := range r.Argv {
			res := hookon.Result{Tool: r.Tool, Argv: argv, NotRun: r.NotRun}
			if res.NotRun == "" && !d.Now().Before(deadline) {
				res.NotRun = "deadline" // its turn came after the deadline: never started
			}
			if res.NotRun == "" {
				o := run(ctx, RunIn{Argv: argv, Dir: dir, Deadline: deadline})
				res.Output, res.Exit, res.NotFound, res.Timeout = o.Output, o.Exit, o.NotFound, o.Timeout
			}
			results = append(results, res)
		}
	}
	return hookon.Say(hookon.SayIn{Results: results, Cap: d.Config.Hooks.Max()}).Context, errors.Join(errs...)
}
