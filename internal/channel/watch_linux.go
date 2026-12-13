// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// inotifyWatcher is the real Watcher on Linux: inotify on the file's directory (the file may not exist yet, or be
// replaced), woken only by events naming the file. The descriptor is non-blocking, so os.File parks a Read in the
// runtime's poller: no thread waits and nothing polls; closing it (when the context ends) ends a Read.
type inotifyWatcher struct {
	f    *os.File
	name string
}

// Watch starts watching Path's directory. Make it before reading the file's length, so nothing appended in between is missed.
func Watch(in WatchIn) (Watcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return nil, fmt.Errorf("channel: inotify: %w", err)
	}
	dir := filepath.Dir(in.Path)
	if _, err := unix.InotifyAddWatch(fd, dir, unix.IN_MODIFY|unix.IN_CREATE|unix.IN_MOVED_TO|unix.IN_CLOSE_WRITE); err != nil {
		_ = unix.Close(fd) // the watch failed: that error is the one to report
		return nil, fmt.Errorf("channel: watch %s: %w", dir, err)
	}
	w := &inotifyWatcher{f: os.NewFile(uintptr(fd), "inotify"), name: filepath.Base(in.Path)}
	context.AfterFunc(in.Ctx, func() { _ = w.f.Close() }) // ends a parked Read; a second close is harmless
	return w, nil
}

// Wait reads inotify events until one names the file, or until ctx ends: its end sets a read deadline in the past (a
// fixed instant, not the clock), which wakes the parked Read; the next Wait clears it. A ctx that has ended is answered
// before the file is touched, and an error from the file once ctx has ended is that end: the watcher's own context
// closes the file from another goroutine, so the file may be gone by the time ctx says so.
func (w *inotifyWatcher) Wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := w.f.SetReadDeadline(time.Time{}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("channel: inotify: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = w.f.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()
	buf := make([]byte, 64*(unix.SizeofInotifyEvent+unix.NAME_MAX+1))
	for {
		n, err := w.f.Read(buf)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("channel: inotify read: %w", err)
		}
		if names(buf[:n], w.name) {
			return nil
		}
	}
}

// names says whether any event in buf (struct inotify_event: wd, mask, cookie, len, then len bytes of name padded with
// NULs) names the file; an overflow of the kernel's queue counts as one, since events may have been lost.
func names(buf []byte, name string) bool {
	for len(buf) >= unix.SizeofInotifyEvent {
		mask := binary.NativeEndian.Uint32(buf[4:8])
		l := int(binary.NativeEndian.Uint32(buf[12:16]))
		if unix.SizeofInotifyEvent+l > len(buf) {
			return true // a cut event cannot be read: wake, the file is read anyway
		}
		if mask&unix.IN_Q_OVERFLOW != 0 {
			return true
		}
		n := buf[unix.SizeofInotifyEvent : unix.SizeofInotifyEvent+l]
		for len(n) > 0 && n[len(n)-1] == 0 {
			n = n[:len(n)-1]
		}
		if string(n) == name {
			return true
		}
		buf = buf[unix.SizeofInotifyEvent+l:]
	}
	return false
}
