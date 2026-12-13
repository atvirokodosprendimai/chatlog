// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/channel"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// The words CHATLOG_KNOW_HOOK takes; empty is KnowAuto.
const (
	KnowAuto = "auto" // on only in a session the SDK started (claude -p): an interactive one hears each line through its channel
	KnowOn   = "on"
	KnowOff  = "off"
)

// KnowMax is the most knowledge lines one prompt prints; the rest are counted, with the read that lists them.
const KnowMax = 10

// KnowHeader opens the knowledge part of a prompt.
const KnowHeader = "new global knowledge since your start:"

// KnowCursorDir is where the prompt hook keeps each session's cursor into the events file: one file per session id,
// holding a byte offset.
func KnowCursorDir(dataDir string) string { return filepath.Join(dataDir, "know-cursor") }

// knowModeIn is the switch as the caller read it from the environment: CHATLOG_KNOW_HOOK and CLAUDE_CODE_ENTRYPOINT.
type knowModeIn struct{ Word, Entrypoint string }

// knowModeOut is whether the knowledge lines are printed; Unknown holds a word that is none of the switch's (On is false).
type knowModeOut struct {
	On      bool
	Unknown string
}

// knowMode reads the switch. auto (or nothing) is on only when the entrypoint starts with "sdk": claude -p says sdk-cli,
// an interactive session says cli. An unknown word turns the lines off; it is said in the log, it never stops the hook.
func knowMode(in knowModeIn) knowModeOut {
	switch strings.ToLower(strings.TrimSpace(in.Word)) {
	case "", KnowAuto:
		return knowModeOut{On: strings.HasPrefix(in.Entrypoint, "sdk")}
	case KnowOn, "1", "true", "yes":
		return knowModeOut{On: true}
	case KnowOff, "0", "false", "no":
		return knowModeOut{}
	}
	return knowModeOut{Unknown: in.Word}
}

// knowTextIn is the event lines read since the cursor, the prefixes of the project's wake follow lines, and the roles
// (the scope role decides which scoped lines a follow line lets through).
type knowTextIn struct {
	Lines   [][]byte
	Follows []string
	Roles   system.Roles
}

// knowText is the knowledge part of a prompt: the lines the channel's translator sends with the knowledge filter, each
// key once (its first line), at most KnowMax of them, then how many more and since when; "" for none.
func knowText(in knowTextIn) string {
	f := channel.Filter{Knowledge: true, Follows: in.Follows, Roles: in.Roles}
	seen := map[string]bool{}
	var items []string
	var first time.Time
	for _, line := range in.Lines {
		o := channel.Translate(channel.TranslateIn{Line: line, Filter: f})
		if !o.Send || seen[o.Note.Meta["key"]] {
			continue
		}
		seen[o.Note.Meta["key"]] = true
		if len(items) == 0 {
			var e kvq.Event
			if err := json.Unmarshal(line, &e); err == nil { // Translate read it already: it is an event line
				first = e.At
			}
		}
		items = append(items, o.Note.Content)
	}
	if len(items) == 0 {
		return ""
	}
	shown := items[:min(len(items), KnowMax)]
	s := KnowHeader + "\n" + strings.Join(shown, "\n")
	if n := len(items) - len(shown); n > 0 {
		s += fmt.Sprintf("\nand %d more: kv_read changed_since %s", n, first.UTC().Format(time.RFC3339))
	}
	return s
}

// knowledge keeps this session's cursor into the events file: SessionStart sets it to the file's end when there is none,
// SessionEnd removes it, and a prompt returns the knowledge lines appended since and moves it past them, so each is
// printed once. A prompt with no cursor yet (the hook installed mid-session) sets it and prints nothing. A failure leaves
// the cursor where it was and prints nothing: the lines are read again at the next prompt.
func (d Deps) knowledge(ctx context.Context, in Input) (string, error) {
	if d.EventsPath == "" || d.CursorDir == "" || !validSession(in.SessionID) {
		return "", nil
	}
	cur := filepath.Join(d.CursorDir, in.SessionID)
	if in.Event == "SessionEnd" {
		if err := os.Remove(cur); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return "", nil
	}
	if !d.Config.Hooks.On(config.PieceKnowledge) {
		return "", nil
	}
	if m := knowMode(knowModeIn{Word: d.KnowHook, Entrypoint: d.Entrypoint}); !m.On {
		if m.Unknown != "" {
			return "", fmt.Errorf("CHATLOG_KNOW_HOOK=%q is not auto, on or off: the knowledge lines are off", m.Unknown)
		}
		return "", nil
	}
	file := &spanFile{File: channel.OSFile{Path: d.EventsPath}}
	off, ok, rerr := readCursor(cur)
	if rerr != nil && !errors.Is(rerr, errBadCursor) {
		return "", rerr
	}
	if !ok { // nothing before this point is shown
		size, err := file.Size()
		if err != nil {
			return "", errors.Join(rerr, err)
		}
		return "", errors.Join(rerr, writeCursor(cur, size))
	}
	if in.Event != "UserPromptSubmit" { // a SessionStart of a session that has its cursor (resume, compact) keeps it
		return "", nil
	}
	lo, err := channel.NewFollower(off).Lines(file)
	if err != nil {
		return "", err
	}
	next := file.next(off, lo)
	if next == off {
		return "", nil
	}
	text := ""
	if len(lo.Lines) > 0 {
		l, err := wake.ReadList(ctx, wake.ReadListIn{Store: d.Store, Project: d.project(in), Roles: d.roles})
		if err != nil {
			return "", err
		}
		text = knowText(knowTextIn{Lines: lo.Lines, Follows: l.FollowPrefixes(), Roles: d.roles})
	}
	if err := writeCursor(cur, next); err != nil {
		return "", err // printed only with the cursor past it: else every prompt would print it again
	}
	return text, nil
}

// validSession says a session id may name a file: letters, digits and '-', as Claude Code's UUIDs are.
func validSession(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !(c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

// spanFile is the events file with its last size and read remembered, so the cursor can stop at the end of the last
// finished line: the follower keeps an unfinished line in memory, which a hook, one process per event, does not keep.
type spanFile struct {
	channel.File
	size, from int64
	n          int
	read       bool
}

func (s *spanFile) Size() (int64, error) {
	n, err := s.File.Size()
	s.size = n
	return n, err
}

func (s *spanFile) ReadFrom(off int64, max int) ([]byte, error) {
	b, err := s.File.ReadFrom(off, max)
	s.from, s.n, s.read = off, len(b), true
	return b, err
}

// next is the cursor after one read from off: past the last finished line. With nothing read, the file was as long as
// off, or shorter (replaced, 0 now). A full read with no finished line in it is skipped whole: no push writes such a line,
// and the rest of it reads as a line that is not an event.
func (s *spanFile) next(off int64, lo channel.LinesOut) int64 {
	if !s.read {
		return min(off, s.size)
	}
	if len(lo.Lines) == 0 && s.n >= channel.ReadMax {
		return s.from + int64(s.n)
	}
	n := s.from
	for _, l := range lo.Lines {
		n += int64(len(l)) + 1
	}
	return n
}

// errBadCursor is a cursor file that holds no offset: it is set again to the file's end, and said in the log.
var errBadCursor = errors.New("knowledge cursor holds no offset")

// readCursor is the offset a cursor file holds; ok is false when there is none (or errBadCursor when it is not one).
func readCursor(p string) (off int64, ok bool, err error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n < 0 {
		return 0, false, fmt.Errorf("%s: %q: %w", p, b, errBadCursor)
	}
	return n, true, nil
}

// writeCursor writes a cursor file whole or not at all: a temporary file renamed over it.
func writeCursor(p string, off int64) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(p)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.WriteString(strconv.FormatInt(off, 10) + "\n")
	if err := errors.Join(werr, f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), p); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}
