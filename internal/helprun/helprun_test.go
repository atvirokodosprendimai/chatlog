// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package helprun

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
)

// fakeRun is a Fake Exec over a fake clock: each call is recorded, moves the clock by advance, and answers by argv[0]
// from outs, or with the help text of its words.
type fakeRun struct {
	now     time.Time
	advance time.Duration
	outs    map[string]ExecOut
	calls   []ExecIn
}

func (f *fakeRun) Now() time.Time { return f.now }

func (f *fakeRun) Exec(ctx context.Context, in ExecIn) ExecOut {
	f.calls = append(f.calls, in)
	f.now = f.now.Add(f.advance)
	prog := in.Argv[0]
	if o, ok := f.outs[prog]; ok {
		return o
	}
	return ExecOut{Output: helpOf(in.Argv)}
}

// helpOf is the fake help text of argv.
func helpOf(argv []string) string {
	return `help of ` + strings.Join(argv, ` `)
}

func TestStep(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	homeDir := sep + `h` + sep + `u`
	fromHome := homePrefix + `bin` + sep + `x`
	madeHome := homeDir + sep + `bin` + sep + `x`
	two := hookon.Run{Tool: `mytool`, Argv: [][]string{{`mytool`, `instructions`}, {`mytool`, `--help`}}}
	cases := []struct {
		name    string
		runs    []hookon.Run
		home    string
		advance time.Duration
		outs    map[string]ExecOut
		cap     int
		calls   [][]string // the argv of each Exec call, in order
		want    []hookon.Result
	}{
		{name: `no runs: no text, nothing run`},
		{name: `two lines run in order, each said`, runs: []hookon.Run{two}, advance: time.Second,
			calls: [][]string{{`mytool`, `instructions`}, {`mytool`, `--help`}},
			want: []hookon.Result{
				{Tool: `mytool`, Argv: []string{`mytool`, `instructions`}, Output: helpOf([]string{`mytool`, `instructions`})},
				{Tool: `mytool`, Argv: []string{`mytool`, `--help`}, Output: helpOf([]string{`mytool`, `--help`})}}},
		{name: `a NotRun of the plan is kept, nothing run`, home: homeDir,
			runs: []hookon.Run{{Tool: `x`, Argv: [][]string{{fromHome, `--help`}}, NotRun: noHome}},
			want: []hookon.Result{{Tool: `x`, Argv: []string{fromHome, `--help`}, NotRun: noHome}}},
		{name: `the deadline cuts at the boundary: a turn at Now == deadline never starts`, advance: 2 * time.Second,
			runs: []hookon.Run{
				{Tool: `a`, Argv: [][]string{{`a`, `help`}, {`a`, `-h`}, {`a`, `--help`}}},
				{Tool: `b`, Argv: [][]string{{`b`, `help`}}}},
			calls: [][]string{{`a`, `help`}, {`a`, `-h`}},
			want: []hookon.Result{
				{Tool: `a`, Argv: []string{`a`, `help`}, Output: helpOf([]string{`a`, `help`})},
				{Tool: `a`, Argv: []string{`a`, `-h`}, Output: helpOf([]string{`a`, `-h`})},
				{Tool: `a`, Argv: []string{`a`, `--help`}, NotRun: `deadline`},
				{Tool: `b`, Argv: []string{`b`, `help`}, NotRun: `deadline`}}},
		{name: `a deadline cut keeps the own NotRun of the plan`, advance: 5 * time.Second,
			runs: []hookon.Run{
				{Tool: `a`, Argv: [][]string{{`a`, `help`}}},
				{Tool: `x`, Argv: [][]string{{fromHome, `help`}}, NotRun: noHome}},
			calls: [][]string{{`a`, `help`}},
			want: []hookon.Result{
				{Tool: `a`, Argv: []string{`a`, `help`}, Output: helpOf([]string{`a`, `help`})},
				{Tool: `x`, Argv: []string{fromHome, `help`}, NotRun: noHome}}},
		{name: `a program written from home is made the home of the caller, a trailing separator dropped`, home: homeDir + sep,
			runs:  []hookon.Run{{Tool: `x`, Argv: [][]string{{fromHome, `instructions`, `--core`}}}},
			calls: [][]string{{madeHome, `instructions`, `--core`}},
			want:  []hookon.Result{{Tool: `x`, Argv: []string{madeHome, `instructions`, `--core`}, Output: helpOf([]string{madeHome, `instructions`, `--core`})}}},
		{name: `no home: that line is not run and says why, the next tool still runs`,
			runs:  []hookon.Run{{Tool: `x`, Argv: [][]string{{fromHome, `help`}}}, two},
			calls: [][]string{{`mytool`, `instructions`}, {`mytool`, `--help`}},
			want: []hookon.Result{
				{Tool: `x`, Argv: []string{fromHome, `help`}, NotRun: noHome},
				{Tool: `mytool`, Argv: []string{`mytool`, `instructions`}, Output: helpOf([]string{`mytool`, `instructions`})},
				{Tool: `mytool`, Argv: []string{`mytool`, `--help`}, Output: helpOf([]string{`mytool`, `--help`})}}},
		{name: `what the port says reaches the text: not found, a timeout, an exit with output`,
			runs:  []hookon.Run{{Tool: `t`, Argv: [][]string{{`nf`, `help`}, {`slow`, `help`}, {`bad`, `help`}}}},
			outs:  map[string]ExecOut{`nf`: {NotFound: true}, `slow`: {Timeout: true, Output: `part`}, `bad`: {Exit: 2, Output: `usage`}},
			calls: [][]string{{`nf`, `help`}, {`slow`, `help`}, {`bad`, `help`}},
			want: []hookon.Result{
				{Tool: `t`, Argv: []string{`nf`, `help`}, NotFound: true},
				{Tool: `t`, Argv: []string{`slow`, `help`}, Timeout: true, Output: `part`},
				{Tool: `t`, Argv: []string{`bad`, `help`}, Exit: 2, Output: `usage`}}},
		{name: `the cap is the one cap of the whole text`, runs: []hookon.Run{two}, cap: 40,
			calls: [][]string{{`mytool`, `instructions`}, {`mytool`, `--help`}},
			want: []hookon.Result{
				{Tool: `mytool`, Argv: []string{`mytool`, `instructions`}, Output: helpOf([]string{`mytool`, `instructions`})},
				{Tool: `mytool`, Argv: []string{`mytool`, `--help`}, Output: helpOf([]string{`mytool`, `--help`})}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeRun{now: t0, advance: c.advance, outs: c.outs}
			before := deepCopy(c.runs)
			dir := `cwd-of-the-event`
			got := Step(context.Background(), StepIn{Runs: c.runs, Exec: f.Exec, Now: f.Now, Home: c.home, Dir: dir, Cap: c.cap})
			want := StepOut{}
			if c.want != nil {
				want.Context = hookon.Say(hookon.SayIn{Results: c.want, Cap: c.cap}).Context
			}
			if got != want {
				t.Errorf(`context: got %q, want %q`, got.Context, want.Context)
			}
			var calls [][]string
			for _, in := range f.calls {
				calls = append(calls, in.Argv)
				if in.Dir != dir || !in.Deadline.Equal(t0.Add(Budget)) {
					t.Errorf(`call %q: dir %q deadline %v, want %q and %v`, in.Argv, in.Dir, in.Deadline, dir, t0.Add(Budget))
				}
			}
			if !reflect.DeepEqual(calls, c.calls) {
				t.Errorf(`calls: got %q, want %q`, calls, c.calls)
			}
			if !reflect.DeepEqual(c.runs, before) {
				t.Errorf(`the plan was changed: %q, was %q`, c.runs, before)
			}
		})
	}
}

// deepCopy copies runs so a test can see whether Step changed them.
func deepCopy(runs []hookon.Run) []hookon.Run {
	var out []hookon.Run
	for _, r := range runs {
		c := hookon.Run{Tool: r.Tool, NotRun: r.NotRun}
		for _, a := range r.Argv {
			c.Argv = append(c.Argv, append([]string(nil), a...))
		}
		out = append(out, c)
	}
	return out
}

// nl is the newline json.Encoder ends a line with.
const nl = string(rune(10))

// Lines the hook prints, for TestMerge.
const (
	ctxLine    = `{"hookSpecificOutput":{"additionalContext":"memory","hookEventName":"PreToolUse"}}` + nl
	denyLine   = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no"}}` + nl
	helpLine   = `{"hookSpecificOutput":{"additionalContext":"help","hookEventName":"PreToolUse"}}` + nl
	blockLine  = `{"decision":"block","reason":"recall first"}` + nl
	bothLine   = `{"hookSpecificOutput":{"additionalContext":"memory\nhelp","hookEventName":"PreToolUse"}}` + nl
	emptyLine  = `{"hookSpecificOutput":{"additionalContext":"","hookEventName":"PreToolUse"}}` + nl
	denyHelp   = `{"hookSpecificOutput":{"additionalContext":"help","hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no"}}` + nl
	noHSOLine  = `{"x":1}`
	notStrLine = `{"hookSpecificOutput":{"additionalContext":7}}`
	notJSON    = `{oops`
	arrayLine  = `[1]`
)

// mergeCases are the cases of TestMerge: what the hook printed, the context, what is printed instead, and a part of
// the error (empty for none).
var mergeCases = []struct {
	name, out, ctx, want, err string
}{
	{name: `no context: the output unchanged, even one that is no JSON`, out: notJSON, want: notJSON},
	{name: `no context, empty output: still empty`},
	{name: `empty output: one line of the context`, ctx: `help`, want: helpLine},
	{name: `white space only is empty`, out: nl, ctx: `help`, want: helpLine},
	{name: `a context there: the help after it on a new line`, out: ctxLine, ctx: `help`, want: bothLine},
	{name: `an empty context there: the help alone`, out: emptyLine, ctx: `help`, want: helpLine},
	{name: `a deny keeps its decision and reason`, out: denyLine, ctx: `help`, want: denyHelp},
	{name: `not JSON: unchanged, an error`, out: notJSON, ctx: `help`, want: notJSON, err: `not one JSON object`},
	{name: `a JSON array: unchanged, an error`, out: arrayLine, ctx: `help`, want: arrayLine, err: `not one JSON object`},
	{name: `JSON null: unchanged, an error`, out: `null`, ctx: `help`, want: `null`, err: `not one JSON object`},
	{name: `a block: unchanged, an error`, out: blockLine, ctx: `help`, want: blockLine, err: `decision`},
	{name: `no hookSpecificOutput: unchanged, an error`, out: noHSOLine, ctx: `help`, want: noHSOLine, err: `no hookSpecificOutput`},
	{name: `a context that is no string: unchanged, an error`, out: notStrLine, ctx: `help`, want: notStrLine, err: `not a string`},
}

func TestMerge(t *testing.T) {
	for _, c := range mergeCases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Merge(MergeIn{Out: []byte(c.out), Event: `PreToolUse`, Context: c.ctx})
			if string(got.Out) != c.want {
				t.Errorf(`out: got %q, want %q`, got.Out, c.want)
			}
			switch {
			case len(c.err) == 0 && err != nil:
				t.Errorf(`error: %v`, err)
			case len(c.err) > 0 && err == nil:
				t.Errorf(`no error, want one saying %q`, c.err)
			case len(c.err) > 0 && !strings.Contains(err.Error(), c.err):
				t.Errorf(`error: got %v, want one saying %q`, err, c.err)
			}
		})
	}
}

// probeName is a program name no PATH of the host holds: the Real test writes it into a directory of its own.
const probeName = `helprun-probe-7f3a`

// probeScript prints the two variables it was given, its first argument and the directory it runs in.
const probeScript = `#!` + sep + `bin` + sep + `sh` + nl + `echo home=${HOME} p=${PATH} arg=${1} cwd=$(pwd)` + nl

func TestReal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, probeName), []byte(probeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	own, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	cases := []struct {
		name string
		env  Env
		in   ExecIn
		want ExecOut
	}{
		{name: `found only through the PATH given, run with that PATH and HOME, in Dir`, env: Env{Path: dir, Home: `the-home`},
			in:   ExecIn{Argv: []string{probeName, `--help`}, Dir: empty},
			want: ExecOut{Output: `home=the-home p=` + dir + ` arg=--help cwd=` + empty + nl}},
		{name: `a Dir that is no directory: run in the own one`, env: Env{Path: dir, Home: `h`},
			in:   ExecIn{Argv: []string{probeName, `help`}, Dir: filepath.Join(dir, `missing`)},
			want: ExecOut{Output: `home=h p=` + dir + ` arg=help cwd=` + own + nl}},
		{name: `a PATH without it: not found`, env: Env{Path: empty, Home: `h`},
			in:   ExecIn{Argv: []string{probeName, `--help`}},
			want: ExecOut{NotFound: true}},
		{name: `an absolute name runs as written, whatever the PATH`, env: Env{Path: empty, Home: `h`},
			in:   ExecIn{Argv: []string{filepath.Join(dir, probeName), `-h`}, Dir: empty},
			want: ExecOut{Output: `home=h p=` + empty + ` arg=-h cwd=` + empty + nl}},
		{name: `a relative name with a slash is never run from the directory`, env: Env{Path: dir, Home: `h`},
			in:   ExecIn{Argv: []string{`.` + sep + probeName, `--help`}, Dir: dir},
			want: ExecOut{NotFound: true}},
		{name: `no argv: not found`, env: Env{Path: dir}, want: ExecOut{NotFound: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Real(c.env)(context.Background(), c.in); got != c.want {
				t.Errorf(`got %+v, want %+v`, got, c.want)
			}
		})
	}
}

// A planned argv is run only in the help shape, whoever planned it: a run that comes over the wire is never more than a
// help call. Until, when earlier than Budget, is the deadline of every run.
func TestStepRunsOnlyHelpCallsAndEndsByUntil(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	f := &fakeRun{now: t0}
	runs := []hookon.Run{{Tool: `x`, Argv: [][]string{{`x`, `--help`}, {`rm`, `-rf`, `/`}, {`x`}, {}, {`x`, `--help`, `--core`, `$(id)`}}}}
	until := t0.Add(time.Second)
	got := Step(context.Background(), StepIn{Runs: runs, Exec: f.Exec, Now: f.Now, Until: until})
	if len(f.calls) != 1 || !reflect.DeepEqual(f.calls[0].Argv, []string{`x`, `--help`}) {
		t.Fatalf(`ran %+v, want only x --help`, f.calls)
	}
	if !f.calls[0].Deadline.Equal(until) {
		t.Fatalf(`deadline %v, want Until %v`, f.calls[0].Deadline, until)
	}
	want := hookon.Say(hookon.SayIn{Results: []hookon.Result{
		{Tool: `x`, Argv: []string{`x`, `--help`}, Output: helpOf([]string{`x`, `--help`})},
		{Tool: `x`, Argv: []string{`rm`, `-rf`, `/`}, NotRun: hookon.NotHelp},
		{Tool: `x`, Argv: []string{`x`}, NotRun: hookon.NotHelp},
		{Tool: `x`, Argv: []string{}, NotRun: hookon.NotHelp},
		{Tool: `x`, Argv: []string{`x`, `--help`, `--core`, `$(id)`}, NotRun: hookon.NotHelp},
	}}).Context
	if got.Context != want {
		t.Fatalf(`said %q, want %q`, got.Context, want)
	}
	// Until later than Budget: Budget holds
	f2 := &fakeRun{now: t0}
	Step(context.Background(), StepIn{Runs: runs[:1], Exec: f2.Exec, Now: f2.Now, Until: t0.Add(time.Hour)})
	if len(f2.calls) != 1 || !f2.calls[0].Deadline.Equal(t0.Add(Budget)) {
		t.Fatalf(`ran %+v, want one run under Budget`, f2.calls)
	}
}
