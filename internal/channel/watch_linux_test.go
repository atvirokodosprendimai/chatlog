// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// The real watcher wakes when the file is made or written, and ends with the watcher's context. Events queued before
// Wait are kept by the kernel, so no wall time is needed: the write happens first, Wait returns at once. Which records
// wake it is TestNamesReadsInotifyRecords.
func TestInotifyWatcherWakesOnTheFileAndEndsWithTheContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue-events.jsonl")
	ctx, cancel := context.WithCancel(t.Context())
	w, err := Watch(WatchIn{Ctx: ctx, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.Wait(ctx); err != nil {
		t.Fatalf("the file was made and written: %v", err)
	}
	cancel()
	if err := w.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("a Wait after the context ended: %v", err)
	}
}

// A Wait ends with its own context too, though the watcher's lives on; the next Wait with a live context still wakes.
// No clock is used, so a Wait that ignored its context would hang here until go test's -timeout, not fail at once.
func TestInotifyWaitEndsWithItsOwnContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue-events.jsonl")
	w, err := Watch(WatchIn{Ctx: t.Context(), Path: path})
	if err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := w.Wait(ended); !errors.Is(err, context.Canceled) {
		t.Fatalf("a Wait whose context ended: %v", err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.Wait(t.Context()); err != nil {
		t.Fatalf("the next Wait wakes on the file: %v", err)
	}
}

// The watcher's own context closes its file from another goroutine (Watch's AfterFunc), so a Wait may meet the file
// already closed. Closing it here plays that goroutine winning the race, with no clock: a Wait whose context has ended
// still says the context ended, and a Wait with a live context on a closed watcher returns an error, never nil or a hang.
func TestInotifyWaitOnAClosedWatcher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue-events.jsonl")
	ctx, cancel := context.WithCancel(t.Context())
	w, err := Watch(WatchIn{Ctx: ctx, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.(*inotifyWatcher).f.Close(); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := w.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("a Wait after the context ended, its file closed first: %v", err)
	}
	if err := w.Wait(t.Context()); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("a Wait with a live context on a closed watcher: %v, want the closed-file error", err)
	}
}

// names reads the kernel's event records: only one naming the file (NULs padding the name dropped) or an overflow wakes.
func TestNamesReadsInotifyRecords(t *testing.T) {
	rec := func(mask uint32, name string, pad int) []byte {
		n := append([]byte(name), make([]byte, pad)...)
		b := make([]byte, unix.SizeofInotifyEvent, unix.SizeofInotifyEvent+len(n))
		binary.NativeEndian.PutUint32(b[4:8], mask)
		binary.NativeEndian.PutUint32(b[12:16], uint32(len(n)))
		return append(b, n...)
	}
	cat := func(bs ...[]byte) []byte {
		var out []byte
		for _, b := range bs {
			out = append(out, b...)
		}
		return out
	}
	for _, c := range []struct {
		name string
		buf  []byte
		want bool
	}{
		{"the file", rec(unix.IN_MODIFY, "ev.jsonl", 8), true},
		{"another file only", rec(unix.IN_MODIFY, "chatlog.db-wal", 2), false},
		{"another, then the file", cat(rec(unix.IN_MODIFY, "chatlog.db", 6), rec(unix.IN_CREATE, "ev.jsonl", 0)), true},
		{"a longer name sharing the start", rec(unix.IN_MODIFY, "ev.jsonl.bak", 4), false},
		{"overflow", rec(unix.IN_Q_OVERFLOW, "", 0), true},
		{"a cut record", rec(unix.IN_MODIFY, "ev.jsonl", 8)[:unix.SizeofInotifyEvent+3], true},
		{"nothing", nil, false},
	} {
		if got := names(c.buf, "ev.jsonl"); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
