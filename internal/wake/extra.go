// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// The parts a dump adds beside the wake list when wake.json asks for them (all off at their zero value):
// the output of each wake command and the newest chat. A manifest beside the pages records when the dump was made, for
// which owed wakes, each page's sum and where each part starts, so `chatlog wake done` can refuse a dump that is old, not
// whole, or without a part the config asks for. The pages are what they always were when no part is asked for.
const (
	// RunMax is the most of one command's output that goes into a dump; more is cut at a line end and says so.
	RunMax = 256 << 10
	// MaxDumpAge is the oldest dump `chatlog wake done` takes: a session that read an older one did not load the state now.
	MaxDumpAge = time.Hour
	// ArmGrace is how long after a dump was made a wake may be armed and still be finished by it. A pre-clear hook makes
	// the dump a few seconds before the cleared session arms its wake, and the dump holds the state that wake asks for.
	ArmGrace = time.Minute
	// ManifestName is the file beside the pages that says what the dump holds; never a page.
	ManifestName = ".wake-dump.json"
	manifestMax  = 1 << 20
	chatHeader   = "=== CHAT "
	runHeader    = "=== RUN "
)

// Runner runs one wake command and returns its output (stdout and stderr). It is the one door to the processes, so a test
// gives a fake; the real one (cmd/chatlog runWakeCommand) bounds the run by the command's time and keeps RunMax+1 bytes,
// so a longer output is seen as cut.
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
	ChatErr  string // the chat could not be read: the part says so
}

// ReadExtras runs the commands, in order, and reads the chat. A command or a chat read that fails is a part that says
// so, never an error of the dump: the session reads what failed.
func ReadExtras(ctx context.Context, in ExtrasIn) Extras {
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
			x.ChatErr = err.Error()
		}
		x.Chat, x.ChatNext = items, next
	}
	return x
}

// cutAtLine is the first max bytes of s (which is longer), ended at the last line end in them, else at a rune's start.
func cutAtLine(s string, max int) string {
	return domain.CutAtLine(domain.CutAtLineIn{Text: s, Max: max}).Text
}

// DumpIn is a dump's whole content: the list read, the recent keys, the parts beside it, and the cap of the whole.
type DumpIn struct {
	Report Report
	Recent Recent
	Extras Extras
	// MaxBytes is the cap of the whole dump: the list, the recent keys, the runs and the chat together. Past it, in this
	// order, go the oldest exchanges, the start of the newest, the commands' output (the last command's first), the
	// oldest recent keys, the list's end; a last line says what went. 0: no cap.
	MaxBytes int
}

// PartAt is a part's header and where it starts in the dump's text.
type PartAt struct {
	Header string `json:"header"`
	At     int    `json:"at"`
}

// Composed is a dump's text, where each part starts, and how many exchanges the chat part and keys the recent part show.
type Composed struct {
	Text        string
	Parts       []PartAt
	ChatShown   int
	RecentShown int
	Cut         string // what the cap took, "" when nothing
}

// capRoom is held back from the cap for the lines Compose writes around the parts: the chat's header and the cut line (its
// list and chat entries); runRoom for each command's header and its entry in the cut line; recentRoom for the recent
// part's header, its line of the keys left out and that line's entry in the cut line.
const (
	capRoom    = 600
	runRoom    = 300
	recentRoom = 700
)

// Compose makes a dump's text: the list's content as before, then the recent keys, then each command's part, then the
// chat, cut to MaxBytes in all. It is the one place that writes the part headers.
func Compose(in DumpIn) Composed {
	list := in.Report.Content()
	var recent []string
	if in.Recent.On && in.Recent.Err == "" {
		recent = recentItems(in.Recent, wholeInList(in.Report))
	}
	recentKept, recentLeft := len(recent), ""
	outs := make([]string, len(in.Extras.Runs))
	for i, r := range in.Extras.Runs {
		outs[i] = r.Out
	}
	var items []string
	fetched := 0
	if in.Extras.ChatOn && in.Extras.ChatErr == "" {
		for _, e := range in.Extras.Chat {
			items = append(items, fmt.Sprintf("=== chat #%d %s\n%s\n", e.ID, e.Time.UTC().Format(time.RFC3339), strings.TrimRight(e.Text, "\n")))
			fetched += len(items[len(items)-1])
		}
	}
	first := 0 // the oldest exchange kept
	var cuts []string
	runsCut := map[int]bool{}
	listCut := false
	if in.MaxBytes > 0 {
		size := len(list) + fetched + len(outs)*runRoom
		if in.Recent.On {
			size += recentRoom
		}
		for _, r := range recent {
			size += len(r)
		}
		if in.Extras.ChatOn {
			size += capRoom
		} else {
			size += capRoom / 3
		}
		for _, o := range outs {
			size += len(o)
		}
		over := func() int { return size - in.MaxBytes }
		for first < len(items)-1 && over() > 0 { // the oldest exchanges first, whole
			size -= len(items[first])
			first++
		}
		if n := len(items); n > 0 && over() > 0 { // then the newest one's start: its end stays, from a line start
			last := items[n-1]
			keep := len(last) - over()
			s := ""
			if keep > 0 {
				s = last[len(last)-keep:]
				if i := strings.IndexByte(s, '\n'); i >= 0 {
					s = s[i+1:]
				} else {
					s = ""
				}
			}
			id := in.Extras.Chat[n-1].ID
			items[n-1] = fmt.Sprintf("=== chat #%d (its start is cut: chat_get id=%d)\n%s", id, id, s)
			size += len(items[n-1]) - len(last)
			cuts = append(cuts, "the start of the newest exchange (chat_get has it whole)")
		}
		if first > 0 {
			cuts = append(cuts, fmt.Sprintf("the %d oldest of %d exchanges", first, len(items)))
		}
		for i := len(outs) - 1; i >= 0 && over() > 0; i-- { // then the commands' output, the last command's first
			if outs[i] == "" {
				continue
			}
			old := len(outs[i])
			outs[i] = cutAtLine(outs[i], max(old-over(), 0))
			size -= old - len(outs[i])
			runsCut[i] = true
			cuts = append(cuts, fmt.Sprintf("the end of %s's output (%d of %d bytes kept)", in.Extras.Runs[i].Name, len(outs[i]), old))
		}
		for recentKept > 0 && over() > 0 { // then the oldest recent keys, whole
			recentKept--
			size -= len(recent[recentKept])
		}
		if recentKept < len(recent) {
			recentLeft = fmt.Sprintf("%d of %d keys left out (the oldest): %s", len(recent)-recentKept, len(recent), in.Recent.recentCall())
			cuts = append(cuts, "the recent keys' "+recentLeft)
		}
		if over() > 0 && list != "" { // last, the list's end
			old := len(list)
			list = cutAtLine(list, max(old-over(), 0))
			size -= old - len(list)
			listCut = true
			cuts = append(cuts, fmt.Sprintf("the end of the list (%d of %d bytes kept: read the rest from the files and notes)", len(list), old))
		}
	}
	var c Composed
	var b strings.Builder
	b.WriteString(list)
	if listCut && !strings.HasSuffix(list, "\n") && list != "" {
		b.WriteString("\n")
	}
	if in.Recent.On {
		c.Parts = append(c.Parts, PartAt{recentHeader, b.Len()})
		if in.Recent.Err != "" {
			fmt.Fprintf(&b, "%s(FAILED: %s)\n", recentHeader, oneLine(in.Recent.Err, 200))
		} else {
			fmt.Fprintf(&b, "%s(edited in the %d min before %s: %d keys, newest change first)\n", recentHeader, in.Recent.Minutes, in.Recent.Until.UTC().Format(time.RFC3339), recentKept)
			b.WriteString(strings.Join(recent[:recentKept], ""))
			if recentLeft != "" {
				fmt.Fprintf(&b, "%sCUT by max_bytes: %s\n", recentHeader, recentLeft)
			}
			c.RecentShown = recentKept
		}
	}
	for i, r := range in.Extras.Runs {
		state := ""
		switch {
		case r.Err != "":
			state = " FAILED: " + oneLine(r.Err, 200)
		case r.Cut:
			state = fmt.Sprintf(" CUT at %d bytes", RunMax)
		}
		if runsCut[i] {
			state += " CUT by max_bytes"
		}
		c.Parts = append(c.Parts, PartAt{RunPart(r.Name), b.Len()})
		fmt.Fprintf(&b, "%s%s (%d bytes)%s\n%s", runHeader, r.Name, len(outs[i]), state, outs[i])
		if outs[i] != "" && !strings.HasSuffix(outs[i], "\n") {
			b.WriteString("\n")
		}
	}
	if in.Extras.ChatOn {
		kept := items[first:]
		text := strings.Join(kept, "")
		older := "nothing older"
		switch {
		case first > 0:
			older = fmt.Sprintf("older: chat_tail before=%d", in.Extras.Chat[first].ID)
		case in.Extras.ChatNext > 0:
			older = fmt.Sprintf("older: chat_tail before=%d", in.Extras.ChatNext)
		}
		c.Parts = append(c.Parts, PartAt{chatHeader, b.Len()})
		if in.Extras.ChatErr != "" {
			fmt.Fprintf(&b, "%s(FAILED: %s)\n", chatHeader, oneLine(in.Extras.ChatErr, 200))
		} else {
			fmt.Fprintf(&b, "%s(newest %d of %d bytes fetched, oldest first; %s)\n%s", chatHeader, len(text), fetched, older, text)
			c.ChatShown = len(kept)
		}
	}
	if len(cuts) > 0 {
		c.Cut = strings.Join(cuts, "; ")
		fmt.Fprintf(&b, "=== CUT by max_bytes %d: %s\n", in.MaxBytes, c.Cut)
	}
	c.Text = b.String()
	return c
}

// DumpText is Compose's text.
func DumpText(in DumpIn) string { return Compose(in).Text }

// RunPart is the header a command's part starts with; the chat's is chatHeader.
func RunPart(name string) string { return runHeader + name + " " }

// WantParts lists the parts a dump must hold for a wake section: each command's, and the chat's when it is on.
func WantParts(w config.Wake) []string {
	var p []string
	for _, c := range w.Commands {
		p = append(p, RunPart(c.Name))
	}
	if w.ChatBytes > 0 {
		p = append(p, chatHeader)
	}
	return p
}

// Loaded is the LOADED line of a dump: the list's counts, then the parts beside it when there are any: recent=N the keys
// the recent part shows (then scope-skipped=M when the scope filter left M global notes out), runs=ok/all, chat=N the
// exchanges shown.
func (in DumpIn) Loaded() string {
	s := in.Report.Loaded()
	var extra []string
	var c Composed
	if in.Recent.On || in.Extras.ChatOn {
		c = Compose(in)
	}
	if in.Recent.On {
		rc := fmt.Sprintf("recent=%d", c.RecentShown)
		if in.Recent.ScopeSkipped > 0 {
			rc += fmt.Sprintf(" scope-skipped=%d", in.Recent.ScopeSkipped)
		}
		extra = append(extra, rc)
	}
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
		extra = append(extra, fmt.Sprintf("chat=%d", c.ChatShown))
	}
	if len(extra) == 0 {
		return s
	}
	head, skipped, _ := strings.Cut(s, "; skipped: ")
	sep := " "
	if in.Report.Project != nil { // a part of its own, not the project layer's counts
		sep = " | "
	}
	return head + sep + strings.Join(extra, " ") + "; skipped: " + skipped
}

// Manifest says what a dump holds, beside its pages.
type Manifest struct {
	Time    time.Time `json:"time"`
	Project string    `json:"project"`
	Groups  []string  `json:"groups"` // the wakes owed when it was made: done finishes these, no other
	Pages   []Page    `json:"pages"`
	Sums    []string  `json:"sums"` // sha256 of each page
	Parts   []PartAt  `json:"parts"`
	Loaded  string    `json:"loaded"`
}

// DoneIn is a finish asked for: the dump dir, the line the session answers with, the parts the config asks for, and the
// clock's now.
type DoneIn struct {
	Dir    string
	Loaded string
	Want   []string
	Now    time.Time
}

// CheckDump says whether the dump in dir is whole and new enough to finish a wake with: the dir is this user's own and
// closed to others, its manifest is there, the dump is at most MaxDumpAge old by the clock, every page it lists is a
// regular file in the dir with its size and sum, and every part the config asks for starts where the manifest says. The
// error says what is wrong and what to run.
func CheckDump(in DoneIn) (Manifest, error) {
	var m Manifest
	if strings.TrimSpace(in.Loaded) == "" || strings.ContainsAny(in.Loaded, "\r\n") {
		return m, errors.New("give the LOADED line you answered with, one line")
	}
	dir := filepath.Clean(in.Dir)
	if fi, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("NO DUMP in %s: run chatlog wake --dump %s first, read every page, then done", dir, dir)
	} else if err != nil {
		return m, err
	} else if err := private(dir, fi); err != nil {
		return m, err
	}
	b, err := readSmall(filepath.Join(dir, ManifestName), manifestMax)
	if errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("NO DUMP in %s: run chatlog wake --dump %s first, read every page, then done", dir, dir)
	}
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil || len(m.Sums) != len(m.Pages) {
		return m, fmt.Errorf("the dump's manifest %s does not read: dump again", filepath.Join(dir, ManifestName))
	}
	switch age := in.Now.Sub(m.Time); {
	case age < -time.Minute:
		return m, fmt.Errorf("the dump is dated %s, ahead of this clock (%s): the clock was set back; dump again", m.Time.UTC().Format(time.RFC3339), in.Now.UTC().Format(time.RFC3339))
	case age > MaxDumpAge:
		return m, fmt.Errorf("DUMP OLDER THAN %v (made %s): dump again, read every page, then done", MaxDumpAge, m.Time.UTC().Format(time.RFC3339))
	}
	var all strings.Builder
	for i, p := range m.Pages {
		base := filepath.Base(p.Path)
		if p.Path != filepath.Join(dir, base) || !pageName.MatchString(base) || strings.HasSuffix(base, ".tmp") {
			return m, fmt.Errorf("the manifest names %s, not a page of %s: dump again", p.Path, dir)
		}
		c, err := readSmall(p.Path, PageMax)
		sum := sha256.Sum256(c)
		if err != nil || len(c) != p.Bytes || hex.EncodeToString(sum[:]) != m.Sums[i] {
			return m, fmt.Errorf("DUMP NOT WHOLE: page %s is missing or changed: dump again", p.Path)
		}
		all.Write(c)
	}
	text := all.String()
	for _, want := range in.Want {
		if !slices.ContainsFunc(m.Parts, func(p PartAt) bool {
			return p.Header == want && p.At >= 0 && p.At <= len(text) && strings.HasPrefix(text[p.At:], want)
		}) {
			return m, fmt.Errorf("DUMP WITHOUT %s: the config asks for it; dump again", strings.TrimSpace(strings.TrimPrefix(want, "=== ")))
		}
	}
	return m, nil
}

// readSmall reads a regular file without following a link and without blocking, at most max bytes (one more is an error).
func readSmall(p string, max int) ([]byte, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", p)
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err == nil && len(b) > max {
		err = fmt.Errorf("%s is over %d bytes", p, max)
	}
	return b, err
}

// DoneSet is DoneSetFor with the default roles.
func DoneSet(groups []string, loaded string) map[string]string {
	return DoneSetFor(system.Roles{}, groups, loaded)
}

// DoneSetFor is the write that finishes the owed wakes for no session: each group's legacy done key under the situations
// role, the LOADED line its value.
func DoneSetFor(roles system.Roles, groups []string, loaded string) map[string]string {
	return DoneSetSession(DoneSetSessionIn{Roles: roles, Groups: groups, Loaded: loaded}).Set
}

// DoneSetSessionIn is the owed groups, the LOADED line and the session (an id or its segment) that answers it.
type DoneSetSessionIn struct {
	Roles   system.Roles
	Session string
	Groups  []string
	Loaded  string
}

// DoneSetSessionOut is the notes to set and the expiry of those that are a session's own.
type DoneSetSessionOut struct{ Set, Expires map[string]string }

// DoneSetSession is the write that finishes the owed wakes of one session: each group's done key <g>/done/<S> under the
// situations role, the LOADED line its value, each standing know.SessionStateExpiry.
func DoneSetSession(in DoneSetSessionIn) DoneSetSessionOut {
	out := DoneSetSessionOut{Set: map[string]string{}, Expires: map[string]string{}}
	for _, g := range slices.Compact(slices.Sorted(slices.Values(in.Groups))) {
		k := doneKey(in.Roles, g, in.Session)
		out.Set[k] = in.Loaded
		if know.SessionSeg(in.Session) != "" {
			out.Expires[k] = know.SessionStateExpiry
		}
	}
	return out
}

// FinishIn is what Finishes decides on: the wakes owed now (with when each was armed) and the dump's manifest.
type FinishIn struct {
	Owed []know.Arm
	Dump Manifest
}

// Finishes is the groups a done may finish: owed now and owed when the dump was made, or armed at most ArmGrace after
// it (a pre-clear hook dumps just before the new session arms its wake). A wake armed later was not in the dump's pages.
func Finishes(in FinishIn) []string {
	var out []string
	for _, a := range in.Owed {
		late := a.Since.Sub(in.Dump.Time)
		if slices.Contains(in.Dump.Groups, a.Group) || (late > 0 && late <= ArmGrace) {
			out = append(out, a.Group)
		}
	}
	return out
}
