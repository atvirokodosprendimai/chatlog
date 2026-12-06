// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

// memFile is the fake File: bytes in memory a test appends to or replaces. sized is closed at the first Size, after
// its length was taken, so a test knows the emitter has its start; sizes counts the calls.
type memFile struct {
	mu    sync.Mutex
	data  []byte
	sizes int
	sized chan struct{}
	once  sync.Once
}

func newMemFile(s string) *memFile { return &memFile{data: []byte(s), sized: make(chan struct{})} }

func (m *memFile) Size() (int64, error) {
	n := func() int64 {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.sizes++
		return int64(len(m.data))
	}()
	m.once.Do(func() { close(m.sized) })
	return n, nil
}

func (m *memFile) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sizes
}

func (m *memFile) ReadFrom(off int64, max int) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	end := min(int(off)+max, len(m.data))
	return bytes.Clone(m.data[off:end]), nil
}

func (m *memFile) append(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = append(m.data, s...)
}

func (m *memFile) replace(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = []byte(s)
}

func lines(t *testing.T, f *Follower, file File) string {
	t.Helper()
	out, err := f.Lines(file)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, l := range out.Lines {
		s = append(s, string(l))
	}
	return strings.Join(s, "|")
}

// The follower starts where it is told, returns only finished lines, keeps an unfinished one until its newline, and
// reads a file that got shorter (replaced) from its start.
func TestFollowerReturnsFinishedLinesFromItsOffset(t *testing.T) {
	file := newMemFile("old\n")
	f := NewFollower(4)
	if got := lines(t, f, file); got != "" {
		t.Fatalf("nothing new: %q", got)
	}
	file.append("a\nb")
	if got := lines(t, f, file); got != "a" {
		t.Fatalf("the finished line only: %q", got)
	}
	file.append("c\n\nd\n")
	if got := lines(t, f, file); got != "bc||d" {
		t.Fatalf("the kept part joins its rest; an empty line is a line: %q", got)
	}
	file.replace("new\n")
	if got := lines(t, f, file); got != "new" {
		t.Fatalf("a shorter file is read from its start: %q", got)
	}
}

// One read stops at ReadMax and says More; the next one reads the rest.
func TestFollowerReadsABigAppendInBoundedParts(t *testing.T) {
	file := newMemFile("")
	f := NewFollower(0)
	file.append(strings.Repeat("x", ReadMax-1) + "\n" + "tail\n")
	out, err := f.Lines(file)
	if err != nil || len(out.Lines) != 1 || !out.More {
		t.Fatalf("first part: %d lines, more %v, %v", len(out.Lines), out.More, err)
	}
	out, err = f.Lines(file)
	if err != nil || len(out.Lines) != 1 || string(out.Lines[0]) != "tail" || out.More {
		t.Fatalf("the rest: %q more %v %v", out.Lines, out.More, err)
	}
}

// A line that grows past ReadMax without a newline is dropped and counted; the tail of it, when its newline comes, is
// read as a line of its own (Translate skips it: not JSON), and the lines after it are read as before.
func TestFollowerDropsAnUnfinishedLinePastReadMax(t *testing.T) {
	file := newMemFile("")
	f := NewFollower(0)
	file.append(strings.Repeat("x", ReadMax))
	if out, err := f.Lines(file); err != nil || out.Dropped != 0 {
		t.Fatalf("ReadMax bytes are kept: %+v %v", out.Dropped, err)
	}
	file.append("y")
	if out, err := f.Lines(file); err != nil || out.Dropped != ReadMax+1 {
		t.Fatalf("one byte past is dropped: %d %v", out.Dropped, err)
	}
	file.append("rest\nnext\n")
	if got := lines(t, f, file); got != "rest|next" {
		t.Fatalf("the dropped line's tail, then the next line: %q", got)
	}
}
