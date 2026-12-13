// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package helprun runs the first-use help on the caller's host (helprun_words.md): the server plans the runs
// (hookon.Decide), the `chatlog hook` client runs them with its own PATH and HOME and adds the text to what it prints.
package helprun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
)

// Budget is the longest all runs of one call may take together (helprun_words.md, "Step"); StepIn.Until may end them
// sooner, so the whole hook ends before Claude Code kills it at 10 s.
const Budget = 4 * time.Second

// outputCap is the most of one run's output kept: the text is cut to the hooks' field cap after.
const outputCap = 64 << 10

// killWait is how long Real waits for a killed group's output to close: it kills the group this much before the
// deadline, so the wait ends inside it.
const killWait = 500 * time.Millisecond

// pathVar and homeVar start the two variables of a run's environment; sep is the path separator; homePrefix starts a
// program path written from the home directory; noHome is why such a path is not run when the caller has no home.
const (
	pathVar    = "PATH="
	homeVar    = "HOME="
	sep        = string(filepath.Separator)
	homePrefix = "~" + sep
	noHome     = "no home directory"
)

// ExecIn is one program to run: its argv (no shell), the directory to run it in ("" the hook's own) and the one
// deadline all runs of the call share.
type ExecIn struct {
	Argv     []string
	Dir      string
	Deadline time.Time
}

// ExecOut is what came of one run: stdout and stderr as one, the exit code, whether the program was not found, and
// whether the deadline cut it.
type ExecOut struct {
	Output   string
	Exit     int
	NotFound bool
	Timeout  bool
}

// Exec is the port that runs one program: Real, or a test's Fake.
type Exec func(ctx context.Context, in ExecIn) ExecOut

// Env is the caller's own environment for the run: PATH and HOME as the hook process holds them.
type Env struct {
	Path, Home string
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

// lookPath finds a bare program name in the absolute directories of path, in order: the first regular file with an
// execute bit this user may run (access X_OK). An absolute name is returned as written; a relative name holding a
// slash is never run (it would resolve against the working directory). "" when not found.
func lookPath(name, path string) string {
	if filepath.IsAbs(name) {
		return name
	}
	if strings.ContainsRune(name, filepath.Separator) {
		return ""
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue // an empty or relative entry: a help never runs from the current directory
		}
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && syscall.Access(p, 1) == nil { // 1 = X_OK
			return p
		}
	}
	return ""
}

// Real returns the real port (helprun_words.md, "Exec"): argv as given (no shell), a bare name looked up in env.Path
// only, stdin empty, an environment of PATH=env.Path and HOME=env.Home only, stdout and stderr as one, in its own
// process group, the whole group killed killWait before the deadline (or when ctx ends), its output waited for at most
// killWait after. Dir is used only when it is an existing directory.
func Real(env Env) Exec {
	return func(ctx context.Context, in ExecIn) ExecOut {
		if len(in.Argv) == 0 {
			return ExecOut{NotFound: true}
		}
		prog := lookPath(in.Argv[0], env.Path)
		if prog == "" {
			return ExecOut{NotFound: true}
		}
		if !in.Deadline.IsZero() {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, in.Deadline.Add(-killWait))
			defer cancel()
		}
		return run(ctx, env, prog, in)
	}
}

// run starts prog with in's words under ctx, as Real says.
func run(ctx context.Context, env Env, prog string, in ExecIn) ExecOut {
	c := exec.CommandContext(ctx, prog, in.Argv[1:]...)
	c.Args[0] = in.Argv[0]
	if st, err := os.Stat(in.Dir); in.Dir != "" && err == nil && st.IsDir() {
		c.Dir = in.Dir
	}
	c.Env = []string{pathVar + env.Path, homeVar + env.Home}
	out := &capped{n: outputCap}
	c.Stdout, c.Stderr = out, out
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = killWait // a child that keeps the output open does not hold the hook past the deadline
	err := c.Run()
	if c.Process != nil {
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL) // whatever came of it: a child left behind goes with the group
	}
	res := ExecOut{Output: out.buf.String()}
	var exit *exec.ExitError
	switch {
	case err != nil && ctx.Err() != nil: // cut by the deadline; a program that ended on its own just before stands
		res.Timeout = true
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist):
		res.NotFound = true
	case errors.Is(err, exec.ErrWaitDelay):
		res.Exit = c.ProcessState.ExitCode() // it exited; a child kept the output open past the wait: its output stands
	case errors.As(err, &exit):
		res.Exit = exit.ExitCode()
	case err != nil:
		res.Exit = -1
	}
	return res
}

// StepIn is the planned runs of one call and what running them needs: the port, the clock, the caller's HOME (for a
// program path written from home in argv[0]), the event's working directory, the one cap of the text
// (hookon.SayIn.Cap) and the latest end the caller allows (zero: none; the deadline is the earlier of it and Budget).
type StepIn struct {
	Runs  []hookon.Run
	Exec  Exec
	Now   func() time.Time
	Home  string
	Dir   string
	Cap   int
	Until time.Time
}

// StepOut is the text for the call's context, "" when nothing was planned.
type StepOut struct {
	Context string
}

// Step runs the planned runs under one shared deadline and says them (helprun_words.md, "Step"): a plan's NotRun is
// kept; an argv not in the help shape is not run (hookon.NotHelp: whoever planned it, only a help call runs here); a
// line whose turn comes at or after the deadline is not run ("deadline"); an argv[0] written from home is made the
// caller's home ("no home directory" without one); else it runs through the port. Then hookon.Say.
func Step(ctx context.Context, in StepIn) StepOut {
	if len(in.Runs) == 0 {
		return StepOut{}
	}
	deadline := in.Now().Add(Budget) // one deadline for all the runs, by the caller's clock
	if !in.Until.IsZero() && in.Until.Before(deadline) {
		deadline = in.Until // the hook as a whole must end in time: the help gets what is left
	}
	var results []hookon.Result
	for _, r := range in.Runs {
		for _, argv := range r.Argv {
			res := hookon.Result{Tool: r.Tool, Argv: argv, NotRun: r.NotRun}
			if res.NotRun == "" && (len(argv) == 0 || !hookon.HelpArgs(argv[1:])) {
				res.NotRun = hookon.NotHelp
			}
			if res.NotRun == "" && !in.Now().Before(deadline) {
				res.NotRun = "deadline" // its turn came after the deadline: never started
			}
			if res.NotRun == "" {
				res.Argv, res.NotRun = homed(argv, in.Home)
			}
			if res.NotRun == "" {
				o := in.Exec(ctx, ExecIn{Argv: res.Argv, Dir: in.Dir, Deadline: deadline})
				res.Output, res.Exit, res.NotFound, res.Timeout = o.Output, o.Exit, o.NotFound, o.Timeout
			}
			results = append(results, res)
		}
	}
	return StepOut{Context: hookon.Say(hookon.SayIn{Results: results, Cap: in.Cap}).Context}
}

// homed joins base and an argv[0] that starts with homePrefix (a new argv; the plan's is never changed), and says why
// not when base is "". Any other argv is returned as it is.
func homed(argv []string, base string) ([]string, string) {
	rest, ok := strings.CutPrefix(argv[0], homePrefix)
	switch {
	case !ok:
		return argv, ""
	case base == "":
		return argv, noHome
	}
	return append([]string{strings.TrimSuffix(base, sep) + sep + rest}, argv[1:]...), ""
}

// MergeIn is the one JSON line the hook printed (maybe empty), the event's name and the text to add.
type MergeIn struct {
	Out     []byte
	Event   string
	Context string
}

// MergeOut is what the hook prints instead.
type MergeOut struct {
	Out []byte
}

// Merge adds Context to what the hook prints (helprun_words.md, "Merge"): Context "" leaves Out as it is; an empty Out
// becomes one hookSpecificOutput line; a hookSpecificOutput gets the text after its additionalContext, every other
// field kept. Out of another shape, or a block (decision), is returned unchanged with an error saying why.
func Merge(in MergeIn) (MergeOut, error) {
	if in.Context == "" {
		return MergeOut{Out: in.Out}, nil
	}
	if len(bytes.TrimSpace(in.Out)) == 0 {
		b, err := encode(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": in.Event, "additionalContext": in.Context}})
		if err != nil {
			return MergeOut{Out: in.Out}, err
		}
		return MergeOut{Out: b}, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(in.Out, &top); err != nil {
		return MergeOut{Out: in.Out}, fmt.Errorf("help run: the hook's output is not one JSON object, the help is not added: %w", err)
	} else if top == nil {
		return MergeOut{Out: in.Out}, errors.New("help run: the hook's output is not one JSON object, the help is not added")
	}
	if _, ok := top["decision"]; ok {
		return MergeOut{Out: in.Out}, errors.New("help run: the hook's output is a block (decision), which has no context field: the help is not added")
	}
	var h map[string]json.RawMessage
	if err := json.Unmarshal(top["hookSpecificOutput"], &h); err != nil || h == nil {
		return MergeOut{Out: in.Out}, errors.New("help run: the hook's output has no hookSpecificOutput object, the help is not added")
	}
	text := in.Context
	if raw, ok := h["additionalContext"]; ok {
		var old string
		if err := json.Unmarshal(raw, &old); err != nil {
			return MergeOut{Out: in.Out}, fmt.Errorf("help run: the hook's additionalContext is not a string, the help is not added: %w", err)
		}
		if old != "" {
			text = old + "\n" + in.Context
		}
	}
	b, err := json.Marshal(text)
	if err == nil {
		h["additionalContext"] = b
		b, err = json.Marshal(h)
	}
	if err == nil {
		top["hookSpecificOutput"] = b
		b, err = encode(top)
	}
	if err != nil {
		return MergeOut{Out: in.Out}, err
	}
	return MergeOut{Out: b}, nil
}

// encode writes v as json.Encoder does: one line ending in a newline.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(v); err != nil {
		return nil, fmt.Errorf("help run: the hook's output not encoded: %w", err)
	}
	return b.Bytes(), nil
}
