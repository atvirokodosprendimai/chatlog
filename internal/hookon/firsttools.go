// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/shellwords"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

// The first-use help (firsttools_words.md): three pure steps, Plan, Decide and Say; the client of the hook runs the help
// between Decide and Say on its own host (internal/helprun), the server never starts a program.

const (
	firstCounter = "counter/hook/first-tools/" // + sha16(session + NUL + agent) + "/" + sha16(word)
	maxHelpLines = 3                           // help lines a tool's note holds
	maxRuns      = 3                           // tools run for one call; the rest wait for their next call
	maxHelpFlags = 3                           // flag words a help line may hold after its help word
)

// helpWords are the words one of which is a help line's second word.
var helpWords = []string{"instructions", "--help", "-h", "help"}

// helpFlag is a flag word a help line may hold after its help word: a dash, then letters, digits, - and = only.
var helpFlag = regexp.MustCompile(`^-[A-Za-z0-9=-]+$`)

// idRX is the shape of a session or agent id the piece counts by: no other id reaches a key's hash input.
var idRX = regexp.MustCompile(`^[A-Za-z0-9-]{0,64}$`)

// PlanIn is one Bash call and the registry of first-use tools (firsttools_words.md, "Plan").
type PlanIn struct {
	Registry []store.KV // the notes under Prefix, with their bodies
	Prefix   string     // the registry's prefix, "tools/": a note is <prefix><name>
	Command  string     // the call's command
	Session  string     // the session id, "" none
	Agent    string     // the agent id, "" for the main thread
}

// Use is one registered tool the call runs as a command name.
type Use struct {
	Name    string     // the tool's note name
	Word    string     // the tool's word, its note's value
	Written string     // the command name as written in the call
	Help    bool       // a simple command of the call is one of the tool's help lines
	Key     string     // its counter, per session and agent
	Hash    string     // the sha16 of the tool's word: the rows' key=
	Lines   [][]string // its help lines, each split into words
}

// PlanOut is the tools the call uses, in the order the call names them, their counter keys in the same order, and the
// registry notes or lines skipped, each "<key>: <why>", sorted; Bad only when the call uses some tool.
type PlanOut struct {
	Uses []Use
	Keys []string
	Bad  []string
}

// tool is one registry note that reads: its name, its word, its help lines.
type tool struct {
	name, word string
	lines      [][]string
}

// registry reads the tools of the notes under prefix: a name of one segment, a value of one word without '/', at most
// three help lines (blank and # lines skipped), at least one of them in the help shape; a second note of a word is
// skipped.
func registry(kvs []store.KV, prefix string) ([]tool, []string) {
	kvs = slices.Clone(kvs)
	slices.SortFunc(kvs, func(a, b store.KV) int { return strings.Compare(a.Key, b.Key) })
	var tools []tool
	var bad []string
	first := map[string]string{} // a word's note key
	for _, kv := range kvs {
		name, ok := strings.CutPrefix(kv.Key, prefix)
		switch {
		case !ok:
			continue
		case name == "" || strings.Contains(name, "/"):
			bad = append(bad, kv.Key+": the name is not one segment")
			continue
		case len(strings.Fields(kv.Value)) != 1 || strings.TrimSpace(kv.Value) != kv.Value || strings.Contains(kv.Value, "/"):
			bad = append(bad, kv.Key+": the value is not one word")
			continue
		}
		if k, ok := first[kv.Value]; ok {
			bad = append(bad, kv.Key+": the same tool as "+k)
			continue
		}
		var lines [][]string
		n := 0
		for _, line := range strings.Split(kv.Body, "\n") {
			words := strings.Fields(line)
			if len(words) == 0 || strings.HasPrefix(words[0], "#") {
				continue
			}
			n++
			switch {
			case n > maxHelpLines:
				bad = append(bad, fmt.Sprintf("%s: line %d is past the third", kv.Key, n))
			case !helpLine(words, kv.Value):
				bad = append(bad, fmt.Sprintf("%s: line %d is no help line", kv.Key, n))
			default:
				lines = append(lines, words)
			}
		}
		if len(lines) == 0 {
			bad = append(bad, kv.Key+": no help line")
			continue
		}
		first[kv.Value] = kv.Key
		tools = append(tools, tool{name: name, word: kv.Value, lines: lines})
	}
	slices.Sort(bad)
	return tools, bad
}

// helpLine says whether a line's words are in the help shape of word: the first word (or its base name) the word, then
// HelpArgs of the rest.
func helpLine(words []string, word string) bool {
	return len(words) >= 2 && path.Base(words[0]) == word && HelpArgs(words[1:])
}

// HelpArgs says whether the words after a program are in the help shape: exactly one help word, then at most
// maxHelpFlags flag words. The registry is held to it, and a client checks every planned argv with it again before it
// runs one: a run that comes over the wire is never more than a help call.
func HelpArgs(args []string) bool {
	if len(args) < 1 || len(args) > 1+maxHelpFlags || !slices.Contains(helpWords, args[0]) {
		return false
	}
	for _, w := range args[1:] {
		if !helpFlag.MatchString(w) {
			return false
		}
	}
	return true
}

// NotHelp is why a client does not run a planned argv that is not in the help shape (HelpArgs).
const NotHelp = "not a help line"

// Plan finds the registered tools a call runs (firsttools_words.md, "Plan"): a simple command whose command name
// (Commands) is a tool's word, or a path whose base name is; a help call when one simple command's words are one of
// its lines.
func Plan(in PlanIn) PlanOut {
	if in.Session == "" || !idRX.MatchString(in.Session) || !idRX.MatchString(in.Agent) {
		return PlanOut{} // no session, or an id of another shape: the piece is off for the call
	}
	tools, bad := registry(in.Registry, in.Prefix)
	if len(tools) == 0 {
		return PlanOut{}
	}
	cmds := shellwords.Commands(shellwords.WordsIn{Command: in.Command}).Commands
	var out PlanOut
	for _, c := range cmds {
		for _, t := range tools {
			if path.Base(c.Name) != t.word || slices.ContainsFunc(out.Uses, func(u Use) bool { return u.Name == t.name }) {
				continue
			}
			u := Use{Name: t.name, Word: t.word, Written: c.Name, Key: FirstToolsKey(in.Session, in.Agent, t.word),
				Hash: hash(t.word), Lines: t.lines}
			u.Help = slices.ContainsFunc(cmds, func(c shellwords.Command) bool {
				return slices.ContainsFunc(t.lines, func(l []string) bool { return helpCall(c.Words, l) })
			})
			out.Uses, out.Keys = append(out.Uses, u), append(out.Keys, u.Key)
		}
	}
	if len(out.Uses) > 0 {
		out.Bad = bad
	}
	return out
}

// helpCall says whether a simple command's words are a help line word for word, the first word compared by base name.
func helpCall(words, line []string) bool {
	return len(words) == len(line) && path.Base(words[0]) == path.Base(line[0]) && slices.Equal(words[1:], line[1:])
}

// DecideIn is a plan, the counts of its keys read before any write, and whether another note or a gate refused the
// call. A leading ~/ is not made a home here: the client that runs the help expands it with its own HOME.
type DecideIn struct {
	Plan   PlanOut
	Counts map[string]int64
	Denied bool
}

// Run is one help of a tool to run: each argv is one help line; NotRun says why it is not run, "" when it is (Decide
// always leaves it ""; the client that runs the lines sets it, a line past its deadline).
type Run struct {
	Tool   string
	Argv   [][]string
	NotRun string
}

// Row is one HookOn row: tool first/<name>, input run|count key=<hash>.
type Row struct {
	Tool, Input string
}

// DecideOut is what to run, the counter moves to write first (nil: none), and one row per tool moved.
type DecideOut struct {
	Runs  []Run
	Moves map[string]int64
	Rows  []Row
}

// Decide says what a call's plan runs and counts (firsttools_words.md, "Decide"): a denied call nothing; a help call
// counts; a use at 0 runs its help lines and counts, at most maxRuns tools a call; a use counted already nothing.
func Decide(in DecideIn) DecideOut {
	var out DecideOut
	if in.Denied {
		return out
	}
	move := func(u Use, what string) {
		if out.Moves == nil {
			out.Moves = map[string]int64{}
		}
		out.Moves[u.Key]++
		out.Rows = append(out.Rows, Row{Tool: "first/" + u.Name, Input: what + " key=" + u.Hash})
	}
	for _, u := range in.Plan.Uses {
		switch {
		case u.Help:
			move(u, "count")
		case in.Counts[u.Key] > 0 || len(out.Runs) == maxRuns:
		default:
			prog := program(u)
			r := Run{Tool: u.Name}
			for _, l := range u.Lines {
				r.Argv = append(r.Argv, append([]string{prog}, l[1:]...))
			}
			out.Runs = append(out.Runs, r)
			move(u, "run")
		}
	}
	return out
}

// program is the program a use runs: the command name as written when it is absolute, or starts with ~/ (the client
// that runs it makes the ~/ its own HOME); else the bare word of the tool, found through PATH.
func program(u Use) string {
	if strings.HasPrefix(u.Written, "/") || strings.HasPrefix(u.Written, "~/") {
		return u.Written
	}
	return u.Word
}

// Result is one help line run: the tool, its argv, and what came of it.
type Result struct {
	Tool     string
	Argv     []string
	Output   string // stdout and stderr as one
	Exit     int
	NotFound bool
	Timeout  bool
	NotRun   string // why the line was not run, "" when it ran
}

// SayIn is the results of one call's runs and the one cap for the whole text (0: the hooks' default cap).
type SayIn struct {
	Results []Result
	Cap     int
}

// SayOut is the text for the call's context.
type SayOut struct {
	Context string
}

// escapes are the terminal escapes a text may hold: CSI; OSC, DCS, SOS, PM and APC strings whole (ended by BEL or ST,
// or by the end); and the two-byte ones.
var escapes = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|[\]PX^_][^\x07\x1b]*(\x07|\x1b\\)?|[@-Z\\-_])`)

// clean drops a text's terminal escapes, control bytes (newlines and tabs kept), format characters (bidi overrides,
// zero-width, the tag block U+E0000-E007F among them).
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0, r == 0x2028 || r == 0x2029, unicode.Is(unicode.Cf, r), r >= 0xE0000 && r <= 0xE007F:
			return -1
		}
		return r
	}, escapes.ReplaceAllString(s, ""))
}

// oneLine makes a head line's words one line: a newline or tab is a space.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r == '\r' {
			return ' '
		}
		return r
	}, s)
}

// Say is the text of a call's runs (firsttools_words.md, "The run (the port) and Say"): per run its line, then its
// output; an exit not 0 keeps the output with a note; one line with the reason for an output that is empty, not
// found, a timeout or not run; the whole text cleaned and cut at the one cap.
func Say(in SayIn) SayOut {
	var parts []string
	for _, r := range in.Results {
		head := oneLine("first use of " + r.Tool + " in this session: " + strings.Join(r.Argv, " "))
		body := strings.TrimLeft(strings.TrimRight(clean(r.Output), " \t\n"), "\n")
		why := ""
		switch {
		case r.NotRun != "":
			why = "not run (" + r.NotRun + ")"
		case r.NotFound:
			why = "not found"
		case r.Timeout:
			why = "timed out"
		case r.Exit != 0 && body == "":
			why = fmt.Sprintf("exit %d", r.Exit)
		case r.Exit != 0:
			head += fmt.Sprintf(" (exit %d)", r.Exit)
		case body == "":
			why = "no output"
		}
		if why != "" {
			parts = append(parts, head+": "+why)
		} else {
			parts = append(parts, head+"\n"+body)
		}
	}
	limit := in.Cap
	if limit <= 0 {
		limit = config.DefaultMaxField
	}
	return SayOut{Context: tei.Clip(clean(strings.Join(parts, "\n")), limit)}
}

// FirstToolsKey is the counter key of a tool's word for a session and an agent (firsttools_words.md, "Plan", 4).
func FirstToolsKey(session, agent, word string) string {
	return firstCounter + hash(session+"\x00"+agent) + "/" + hash(word)
}
