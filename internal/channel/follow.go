// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
)

// File is the events file as the emitter reads it: its length now and the bytes from an offset. OSFile is the real one.
type File interface {
	// Size is the file's length; a file that does not exist yet is 0 long.
	Size() (int64, error)
	// ReadFrom reads at most max bytes from off on; fewer at the end of the file.
	ReadFrom(off int64, max int) ([]byte, error)
}

// ReadMax bounds one read of the file: what was appended past it is read on the next turn of the loop.
const ReadMax = 1 << 20

// Follower remembers how far the file was read and the part of a line that was not finished yet.
type Follower struct {
	off     int64
	partial []byte
}

// NewFollower starts at off: the file's length when the session started, so only what is pushed after it is sent.
func NewFollower(off int64) *Follower { return &Follower{off: off} }

// LinesOut is what one read found: the finished lines, More when the read stopped at ReadMax with more to read, and
// Dropped, the bytes of an unfinished line thrown away because it grew past ReadMax without a newline (no push writes
// such a line; the rest of it, when its newline comes, is read as a line that is not an event and skipped).
type LinesOut struct {
	Lines   [][]byte
	More    bool
	Dropped int
}

// Lines reads what was appended since the last call and returns the finished lines; an unfinished last line waits for
// its newline. A file shorter than the offset was replaced (rotated, removed and made again): it is read from its start.
func (f *Follower) Lines(file File) (LinesOut, error) {
	size, err := file.Size()
	if err != nil {
		return LinesOut{}, err
	}
	if size < f.off {
		f.off, f.partial = 0, nil
	}
	if size == f.off {
		return LinesOut{}, nil
	}
	data, err := file.ReadFrom(f.off, ReadMax)
	if err != nil {
		return LinesOut{}, err
	}
	f.off += int64(len(data))
	buf := append(f.partial, data...)
	end := bytes.LastIndexByte(buf, '\n')
	var out LinesOut
	if end >= 0 {
		for line := range bytes.SplitSeq(buf[:end], []byte{'\n'}) {
			out.Lines = append(out.Lines, line)
		}
	}
	f.partial = bytes.Clone(buf[end+1:]) // end is -1 without a newline: all of buf
	if len(f.partial) > ReadMax {
		out.Dropped, f.partial = len(f.partial), nil
	}
	out.More = f.off < size
	return out, nil
}

// OSFile is the real File: the path on disk, opened per read, so a replaced file is the new one.
type OSFile struct{ Path string }

// Size is the length of the file at Path; 0 when it does not exist.
func (o OSFile) Size() (int64, error) {
	st, err := os.Stat(o.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// ReadFrom reads at most max bytes of the file from off.
func (o OSFile) ReadFrom(off int64, max int) ([]byte, error) {
	fh, err := os.Open(o.Path)
	if err != nil {
		return nil, err
	}
	defer fh.Close() // read only: a close error loses nothing
	return io.ReadAll(io.NewSectionReader(fh, off, int64(max)))
}
