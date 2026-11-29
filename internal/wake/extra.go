// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The parts a dump adds beside the wake list when config.json's wake section asks for them (all off at their zero value):
// the output of each wake command and the newest chat. A manifest beside the pages records when the dump was made and
// which parts it holds, so `chatlog wake done` can refuse a dump that is old or not whole. The pages themselves are what
// they always were when no part is asked for.
const (
	// RunMax is the most of one command's output that goes into a dump; more is cut at a line end and says so.
	RunMax = 256 << 10
	// MaxDumpAge is the oldest dump `chatlog wake done` takes: a session that read an older one did not load the state now.
	MaxDumpAge = time.Hour
	// ManifestName is the file beside the pages that says what the dump holds; never a page.
	ManifestName = ".wake-dump.json"
	chatHeader   = "=== CHAT "
	runHeader    = "=== RUN "
)

// Runner runs one wake command and returns its output (stdout and stderr). It is the one door to the processes, so a test
// gives a fake; the real one bounds the run by the command's time and its output by RunMax.
type Runner func(ctx context.Context, c config.WakeCommand) ([]byte, error)

// Run is one command's part as it went into the dump.
type Run struct {
	Name string
	Out  string
	Err  string // the run failed: its error, the output kept as far as it got
	Cut  bool
}

// ExtrasIn is what the parts beside the list need.
type ExtrasIn struct {
	Store   *store.Store
	Project string
	Wake    config.Wake
	Runner  Runner
}

// Extras is the parts read: each command's output, and the chat (oldest first) with the id to page back from.
type Extras struct {
	Runs     []Run
	Chat     []store.Tailed
	ChatNext int64
	ChatOn   bool
}

// ReadExtras runs the commands, in order, and reads the chat. A command that fails is a part that says so, never an
// error of the dump: the session reads what failed.
func ReadExtras(ctx context.Context, in ExtrasIn) (Extras, error) {
	var x Extras
	for _, c := range in.Wake.Commands {
		out, err := in.Runner(ctx, c)
		r := Run{Name: c.Name, Out: string(out)}
		if err != nil {
			r.Err = err.Error()
		}
		if len(r.Out) > RunMax {
			r.Out, r.Cut = cutAtLine(r.Out, RunMax), true
		}
		x.Runs = append(x.Runs, r)
	}
	if in.Wake.ChatBytes > 0 {
		x.ChatOn = true
		items, next, err := in.Store.Tail(ctx, in.Project, store.OriginMain, 0, in.Wake.ChatBytes)
		if err != nil {
			return x, err
		}
		x.Chat, x.ChatNext = items, next
	}
	return x, nil
}

func cutAtLine(s string, max int) string {
	s = s[:max]
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[:i+1]
	}
	return s
}

// DumpIn is a dump's whole content: the list read, the parts beside it, and the cap of the whole.
type DumpIn struct {
	Report   Report
	Extras   Extras
	MaxBytes int // the cap of the whole dump; 0: none. The chat gets what the rest leaves, at least config.ChatFloor.
}

// DumpText is the text a dump pages: the list's content as before, then each command's part, then the chat, newest kept
// when the cap takes some of it.
func DumpText(in DumpIn) string {
	var b strings.Builder
	b.WriteString(in.Report.Content())
	for _, r := range in.Extras.Runs {
		state := ""
		switch {
		case r.Err != "":
			state = " FAILED: " + oneLine(r.Err, 200)
		case r.Cut:
			state = fmt.Sprintf(" CUT at %d bytes", RunMax)
		}
		fmt.Fprintf(&b, "%s%s (%d bytes)%s\n%s", runHeader, r.Name, len(r.Out), state, r.Out)
		if r.Out != "" && !strings.HasSuffix(r.Out, "\n") {
			b.WriteString("\n")
		}
	}
	if !in.Extras.ChatOn {
		return b.String()
	}
	var chat strings.Builder
	for _, e := range in.Extras.Chat {
		fmt.Fprintf(&chat, "=== chat #%d %s\n%s\n", e.ID, e.Time.UTC().Format(time.RFC3339), strings.TrimRight(e.Text, "\n"))
	}
	text, fetched := chat.String(), chat.Len()
	if in.MaxBytes > 0 {
		budget := max(in.MaxBytes-b.Len(), config.ChatFloor)
		if len(text) > budget { // the newest stay: cut from the front, at an exchange's start
			text = text[len(text)-budget:]
			if i := strings.Index(text, "=== chat #"); i >= 0 {
				text = text[i:]
			} else {
				text = ""
			}
		}
	}
	older := "nothing older"
	if in.Extras.ChatNext > 0 {
		older = fmt.Sprintf("older: chat_tail before=%d", in.Extras.ChatNext)
	}
	fmt.Fprintf(&b, "%s(newest %d of %d bytes fetched, oldest first; %s)\n%s", chatHeader, len(text), fetched, older, text)
	return b.String()
}

// Loaded is the LOADED line of a dump: the list's counts, then the parts beside it when there are any.
func (in DumpIn) Loaded() string {
	s := in.Report.Loaded()
	var extra []string
	if len(in.Extras.Runs) > 0 {
		ok := 0
		for _, r := range in.Extras.Runs {
			if r.Err == "" {
				ok++
			}
		}
		extra = append(extra, fmt.Sprintf("runs=%d/%d", ok, len(in.Extras.Runs)))
	}
	if in.Extras.ChatOn {
		extra = append(extra, fmt.Sprintf("chat=%d", len(in.Extras.Chat)))
	}
	if len(extra) == 0 {
		return s
	}
	head, skipped, _ := strings.Cut(s, "; skipped: ")
	return head + " " + strings.Join(extra, " ") + "; skipped: " + skipped
}

// Manifest says what a dump holds, beside its pages.
type Manifest struct {
	Time    time.Time `json:"time"`
	Project string    `json:"project"`
	Pages   []Page    `json:"pages"`
	Parts   []string  `json:"parts"` // the headers the dump must hold: "=== RUN <name>", "=== CHAT "
	Loaded  string    `json:"loaded"`
}

// PartsOf lists the parts a dump of in must hold.
func PartsOf(in DumpIn) []string {
	var p []string
	for _, r := range in.Extras.Runs {
		p = append(p, runHeader+r.Name+" ")
	}
	if in.Extras.ChatOn {
		p = append(p, chatHeader)
	}
	return p
}

// WriteManifest writes the manifest into the dump dir (which Dump made and checked), whole, as a page is written.
func WriteManifest(dir string, m Manifest) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, ManifestName), string(b)+"\n")
}

// DoneIn is a finish asked for: the dump dir, the line the session answers with, and the clock's now.
type DoneIn struct {
	Dir    string
	Loaded string
	Now    time.Time
}

// CheckDump says whether the dump in dir is whole and new enough to finish a wake with: its manifest is there, it is at
// most MaxDumpAge old by the clock, every page it lists is there with its size, and the pages joined hold every part.
// The error says what is wrong and what to run.
func CheckDump(in DoneIn) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(in.Dir, ManifestName))
	if errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("NO DUMP in %s: run chatlog wake --dump %s first, read every page, then done", in.Dir, in.Dir)
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("the dump's manifest %s does not read (%v): dump again", filepath.Join(in.Dir, ManifestName), err)
	}
	if age := in.Now.Sub(m.Time); age > MaxDumpAge || age < -time.Minute {
		return m, fmt.Errorf("DUMP OLDER THAN %v (made %s): dump again, read every page, then done", MaxDumpAge, m.Time.UTC().Format(time.RFC3339))
	}
	var all strings.Builder
	for _, p := range m.Pages {
		if filepath.Dir(p.Path) != filepath.Clean(in.Dir) {
			return m, fmt.Errorf("the manifest names a page outside %s: dump again", in.Dir)
		}
		c, err := os.ReadFile(p.Path)
		if err != nil || len(c) != p.Bytes {
			return m, fmt.Errorf("DUMP NOT WHOLE: page %s is missing or changed: dump again", p.Path)
		}
		all.Write(c)
	}
	text := all.String()
	for _, part := range m.Parts {
		if !strings.HasPrefix(text, part) && !strings.Contains(text, "\n"+part) {
			return m, fmt.Errorf("DUMP WITHOUT %s: dump again", strings.TrimSpace(strings.TrimPrefix(part, "=== ")))
		}
	}
	if strings.TrimSpace(in.Loaded) == "" || strings.ContainsAny(in.Loaded, "\r\n") {
		return m, errors.New("give the LOADED line you answered with, one line")
	}
	return m, nil
}

// DoneSet is the write that finishes the owed wakes: each group's done key, the LOADED line its value.
func DoneSet(groups []string, loaded string) map[string]string {
	set := map[string]string{}
	for _, g := range slices.Compact(slices.Sorted(slices.Values(groups))) {
		set[know.DoneKey(g)] = loaded
	}
	return set
}
