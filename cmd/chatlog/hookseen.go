// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// hookSeenIn is the outside `chatlog hook seen` reads: the file reader (nil: os.ReadFile), so a test passes its own.
type hookSeenIn struct {
	ReadFile func(string) ([]byte, error)
}

// hookSeenCmd prints a message's seen count from a transcript, the same transcript.Seen count the hook appends as
// " (\u00d7N this session)": N = the entries holding the marker + 1, the message about to be written. A shell guard calls it
// instead of grepping the transcript. A transcript that is not there counts 0 (prints 1); one that cannot be read is an
// error (exit 1); a missing flag is a usage error (exit 2).
func hookSeenCmd(in hookSeenIn) *cli.Command {
	if in.ReadFile == nil {
		in.ReadFile = os.ReadFile
	}
	return &cli.Command{
		Name:  "seen",
		Usage: "print N for a message's \" (\u00d7N this session)\": the transcript's entries holding --marker, plus 1 (the message about to be written); the hook's own count, for shell guards",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "transcript", Usage: "the session's transcript (the hook input's transcript_path)"},
			&cli.StringFlag{Name: "marker", Usage: "the message's fixed head, e.g. \"chatlog gate act:\""},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			path, marker := cmd.String("transcript"), cmd.String("marker")
			if path == "" || marker == "" || cmd.Args().Len() > 0 {
				return cli.Exit("chatlog hook seen: give --transcript PATH and --marker TEXT, nothing else", 2)
			}
			b, err := in.ReadFile(path)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return cli.Exit(fmt.Sprintf("chatlog hook seen: %v", err), 1)
			}
			_, err = fmt.Fprintln(cmd.Root().Writer, transcript.CountSeen(transcript.SeenIn{Transcript: b, Marker: marker}).N+1)
			return err
		},
	}
}
