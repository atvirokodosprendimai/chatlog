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

	"github.com/atvirokodosprendimai/chatlog/internal/channel"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/hook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// The words CHATLOG_KNOW_HOOK takes; empty is KnowAuto (the switch is read by domain.KnowMode).
const (
	KnowAuto = domain.KnowAuto
	KnowOn   = domain.KnowOn
	KnowOff  = domain.KnowOff
)

// KnowMax is the most knowledge lines one prompt prints; the rest are counted, with the read that lists them.
const KnowMax = domain.KnowMax

// KnowHeader opens the knowledge part of a prompt.
const KnowHeader = domain.KnowHeader

// KnowCursorDir is where the prompt hook keeps each session's cursor into the events file: one file per session id,
// holding a byte offset.
func KnowCursorDir(dataDir string) string { return filepath.Join(dataDir, "know-cursor") }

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
	var out domain.KnowTextIn
	for _, line := range in.Lines {
		o := channel.Translate(channel.TranslateIn{Line: line, Filter: f})
		if !o.Send || seen[o.Note.Meta["key"]] {
			continue
		}
		seen[o.Note.Meta["key"]] = true
		if len(out.Items) == 0 {
			var e kvq.Event
			if err := json.Unmarshal(line, &e); err == nil { // Translate read it already: it is an event line
				out.First = e.At
			}
		}
		out.Items = append(out.Items, o.Note.Content)
	}
	return domain.KnowText(out).Text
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
	if m := domain.KnowMode(domain.KnowModeIn{Word: d.KnowHook, Entrypoint: d.Entrypoint}); !m.On {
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
func validSession(id string) bool { return domain.ValidSession(domain.ValidSessionIn{ID: id}).OK }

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
	lens := make([]int, len(lo.Lines))
	for i, l := range lo.Lines {
		lens[i] = len(l)
	}
	return domain.Next(domain.NextIn{Off: off, Size: s.size, From: s.from, N: s.n, Read: s.read, LineLens: lens, ReadMax: channel.ReadMax}).Next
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
	c := domain.ParseCursor(domain.CursorIn{Text: string(b)})
	if !c.OK {
		return 0, false, fmt.Errorf("%s: %q: %w", p, b, errBadCursor)
	}
	return c.Off, true, nil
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
	_, werr := f.WriteString(domain.CursorText(off))
	if err := errors.Join(werr, f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), p); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}
